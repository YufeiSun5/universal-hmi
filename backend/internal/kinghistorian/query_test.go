package kinghistorian

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGatewayPipelineKeepsTagAndQualityPrecise(t *testing.T) {
	const tag = "576460752303423579"
	var logins, queries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			logins.Add(1)
			io.WriteString(w, `{"data":{"ret":0,"clientNumber":9223372036854775807}}`)
		case logoutPath:
			io.WriteString(w, `{"data":{"ret":-180999}}`)
		case queryPath:
			queries.Add(1)
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			for _, field := range []string{tag, "9223372036854775807", "$qualitystamp==3", "$qualitystamp==192", "$value", "1001"} {
				if !strings.Contains(string(body), field) {
					t.Errorf("request did not preserve %q: %s", field, body)
				}
			}
			io.WriteString(w, `{"data":{"ret":0,"output":{"keyValueList":[{"key":"ret","value":{"int32Value":0}},{"key":"returndatas","value":{"dataSet":{"fieldNames":["$timestamp","$qualitystamp","$value","$version"],"fieldValues":[{"values":[{"uint64Value":134299104000000000},{"int32Value":3},{"floatValue":0},{"int32Value":0}]}]}}}]}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "fixture", "fixture-secret", "10001", "test-project")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	stamp := parseTime(json.Number("134299104000000000"))
	min := 0.0
	for i := 0; i < 2; i++ {
		res, err := client.Read(t.Context(), tag, Request{Mode: "history", From: stamp.Add(-time.Second), To: stamp.Add(time.Second), Quality: "good", Minimum: &min})
		if err != nil {
			t.Fatal(err)
		}
		rows := res.Series[0].Rows
		if len(rows) != 1 || rows[0].Quality == nil || *rows[0].Quality != 3 ||
			rows[0].Value != json.Number("0") || !rows[0].Time.Equal(stamp) {
			t.Fatalf("unexpected history: %+v", rows)
		}
	}
	if logins.Load() != 1 || queries.Load() != 2 {
		t.Fatalf("sessions=%d queries=%d", logins.Load(), queries.Load())
	}
}

func TestOnlyValidatedSamplingAndStatisticsAreExposed(t *testing.T) {
	from := time.Date(2026, 11, 30, 5, 18, 0, 0, time.UTC)
	to := from.Add(5 * time.Minute)
	if _, _, err := conditionsFor("9", Request{Mode: "trend", Interval: 60}, from, to); err == nil {
		t.Fatal("unverified trend mode was accepted")
	}
	_, names, err := conditionsFor("9", Request{Mode: "stats", Interval: 60}, from, to)
	if err != nil || len(names) != 6 {
		t.Fatalf("statistics: %v %v", names, err)
	}
	result, err := normalizeResult("step", []string{"step"}, [][]record{{
		{"$timestamp": to.Format(time.RFC3339), "$value": 0, "$qualitystamp": 192},
		{"$timestamp": from.Format(time.RFC3339), "$value": 1, "$qualitystamp": 3},
	}}, from, to)
	if err != nil || !result.Series[0].Rows[0].Time.Equal(from) || result.Series[0].Rows[1].Value != 0 {
		t.Fatalf("step was not ordered or lost its zero: %+v %v", result, err)
	}
	if _, err := normalizeResult("step", []string{"step"}, [][]record{{
		{"$timestamp": to.Add(time.Second).Format(time.RFC3339), "$value": 0},
	}}, from, to); err == nil {
		t.Fatal("accepted an out-of-range timestamp")
	}
}
