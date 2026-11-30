package runtime

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/YufeiSun5/universal-hmi/backend/internal/acquisition"
	"github.com/YufeiSun5/universal-hmi/backend/internal/points"
	"github.com/YufeiSun5/universal-hmi/backend/internal/storage"
	"github.com/gopcua/opcua/id"
	uaserver "github.com/gopcua/opcua/server"
	"github.com/gopcua/opcua/ua"
)

func TestOPCUAReadOnlyAcquisition(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	server := uaserver.New(uaserver.EndPoint("127.0.0.1", port),
		uaserver.EnableAuthMode(ua.UserTokenTypeAnonymous),
		uaserver.EnableSecurity(ua.SecurityPolicyURINone, ua.MessageSecurityModeNone))
	namespace := uaserver.NewNodeNameSpace(server, "urn:test:opcua")
	sourceTime := time.Now().UTC().Add(-60 * time.Second).Truncate(time.Millisecond)
	control := make(chan float32, 1)
	control <- 2.5
	node := namespace.AddNewVariableStringNode("液位", func() *ua.DataValue {
		value := <-control
		control <- value
		return &ua.DataValue{
			EncodingMask: ua.DataValueValue | ua.DataValueSourceTimestamp,
			Value:        ua.MustVariant(value), SourceTimestamp: sourceTime,
		}
	})
	rootNamespace, _ := server.Namespace(0)
	rootNamespace.Objects().AddRef(namespace.Objects(), id.Organizes, true)
	namespace.Objects().AddRef(node, id.HasComponent, true)
	for i := 0; i < 130; i++ {
		extra := namespace.AddNewVariableStringNode(fmt.Sprintf("状态%03d", i), true)
		namespace.Objects().AddRef(extra, id.HasComponent, true)
	}
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })

	engine, catalog := setup(t)
	source := acquisition.Source{ID: "ua", Protocol: "opcua", Endpoint: "opc.tcp://127.0.0.1:" + strconv.Itoa(port)}
	if err := engine.Sources([]acquisition.Source{source}); err != nil {
		t.Fatal(err)
	}
	scan, err := engine.ScanOPCUA(t.Context(), source.ID)
	if err != nil || scan.Count != 131 || scan.Truncated {
		t.Fatalf("browse past first page: %+v, %v", scan, err)
	}
	result, err := engine.Discovery(source.ID, "液位", 0, 20)
	if err != nil || result.Connected || result.Total != 1 {
		t.Fatalf("scan must not start acquisition: %+v, %v", result, err)
	}
	if found := result.Items[0]; found.Path != node.ID().String() || found.DataType != "FLOAT" || found.Name != "液位" {
		t.Fatalf("bad candidate: %+v", found)
	}
	if len(catalog.List()) != 0 {
		t.Fatal("scan changed point definitions")
	}
	input := points.CreateInput{Station: "泵站", Name: "液位", SourceType: "opcua", SourceID: source.ID, SourcePath: node.ID().String(), DataType: "FLOAT", StaleMS: 1500}
	point, err := catalog.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Name = "不可写"
	input.Writable = true
	if _, err := catalog.Create(input); err == nil {
		t.Fatal("accepted a write-enabled OPC UA point")
	}
	if _, err = engine.Apply(); err != nil {
		t.Fatal(err)
	}
	if err = engine.Connect(source.ID); err != nil {
		t.Fatal(err)
	}
	waitForValue := func(value float64) {
		t.Helper()
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			sample := engine.Snapshot()["values"].([]storage.Sample)[0]
			if sample.Value == value && sample.Quality == "good" && sample.SourceTime.Equal(sourceTime) {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("point %s did not report %v with its source timestamp", point.ID, value)
	}
	waitForValue(2.5)
	<-control
	control <- 2.75
	waitForValue(2.75)
	engine.Disconnect(source.ID)
	if sample := engine.Snapshot()["values"].([]storage.Sample)[0]; sample.Quality != "offline" {
		t.Fatalf("disconnect should mark sample offline: %+v", sample)
	}
}
