package externaldata

import (
	"reflect"
	"testing"

	"github.com/YufeiSun5/universal-hmi/backend/internal/kinghistorian"
	"github.com/YufeiSun5/universal-hmi/backend/internal/points"
)

func TestHistorianMatchesOnlyUniqueUnclaimedOPCUAPoints(t *testing.T) {
	catalog := []points.Definition{
		{ID: "level", Name: "站内改过名称", SourcePath: "ns=2;s=文林街_液位", SourceType: "opcua"},
		{ID: "ambiguous", Name: "压力", SourceType: "opcua"},
		{ID: "display-first", Name: "供温", SourceType: "opcua"},
		{ID: "other-source", Name: "供温", SourceType: "opcua"},
		{ID: "manual-binding", Name: "用户指定", SourceType: "opcua", HistorianTag: "4"},
		{ID: "already-claimed", Name: "回温", SourceType: "opcua"},
		{ID: "wrong-protocol", Name: "频率", SourceType: "mqtt"},
		{ID: "rename-conflict", Name: "温度", SourcePath: "ns=2;s=启动", SourceType: "opcua"},
	}
	tags := []kinghistorian.Tag{
		{ID: "576460752303423511", Name: "文林街液位"},
		{ID: "576460752303423511", Name: "文林街液位"}, // Duplicate catalog row.
		{ID: "1", Name: "压力"},
		{ID: "2", Name: "压力"},
		{ID: "3", Name: "供温"},
		{ID: "4", Name: "回温"},
		{ID: "5", Name: "频率"},
		{ID: "6", Name: "温度"},
		{ID: "7", Name: "启动"},
	}
	if got := matchHistorianTags(catalog, tags); !reflect.DeepEqual(got, map[string]string{"level": "576460752303423511"}) {
		t.Fatalf("wrong inferred bindings: %#v", got)
	}
}
