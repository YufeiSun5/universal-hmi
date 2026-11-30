package kinghistorian

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHistoryPaginationKeepsEntireIntervalWithCappedUnorderedGateway(t *testing.T) {
	first := time.Date(2026, 11, 30, 5, 18, 0, 0, time.UTC)
	last := first.Add(2050 * time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			io.WriteString(w, `{"data":{"ret":0,"clientNumber":22}}`)
		case logoutPath:
			io.WriteString(w, `{"data":{"ret":0}}`)
		case queryPath:
			var req struct {
				Data map[string]json.RawMessage
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			input, err := readDictionary(req.Data["input"])
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			selector := input["conditions"].([]map[string]any)[0]["recordcondition"].(map[string]any)
			from := parseTime(selector["starttime"])
			to := parseTime(selector["endtime"])
			var rows []map[string]any
			// Model a gateway capped at 1000 rows that does not return them
			// chronologically. The client must not advance using the last row.
			for cursor := last; !cursor.Before(first); cursor = cursor.Add(-time.Second) {
				if cursor.Before(from) || cursor.After(to) || len(rows) >= 1000 {
					continue
				}
				rows = append(rows, map[string]any{"values": []map[string]any{
					{"stringValue": cursor.Format(time.RFC3339)}, {"int32Value": 3}, {"floatValue": 0},
				}})
			}
			data := field("returndatas", "dataSet", map[string]any{
				"fieldNames": []string{"$timestamp", "$qualitystamp", "$value"}, "fieldValues": rows,
			})
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"ret": 0, "output": dict(data)}})
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "fixture", "fixture", "1", "fixture-guid")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	request := Request{Mode: "history", From: first, To: last}
	seen := 0
	for {
		result, err := client.Read(t.Context(), "9", request)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range result.Series[0].Rows {
			if want := first.Add(time.Duration(seen) * time.Second); !row.Time.Equal(want) {
				t.Fatalf("row %d = %s, expected %s", seen, row.Time, want)
			}
			seen++
		}
		if result.NextFrom == nil {
			break
		}
		request.PageFrom = *result.NextFrom
	}
	if seen != 2051 {
		t.Fatalf("returned %d rows", seen)
	}
}

func TestStepAndStatisticsContinueAtTheirNextBoundary(t *testing.T) {
	start := time.Date(2026, 11, 30, 5, 18, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			io.WriteString(w, `{"data":{"ret":0,"clientNumber":22}}`)
		case logoutPath:
			io.WriteString(w, `{"data":{"ret":0}}`)
		case queryPath:
			io.WriteString(w, `{"data":{"ret":0,"output":{"keyValueList":[{"key":"returndatas","value":{"dataSetArray":{"dataSetList":[]}}}]}}}`)
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "fixture", "fixture", "1", "fixture-guid")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, tc := range []struct {
		mode     string
		interval int
		gap      time.Duration
	}{
		{"step", 1, time.Second},
		{"stats", 60, time.Millisecond},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			req := Request{Mode: tc.mode, Interval: tc.interval, From: start,
				To: start.Add(1020 * time.Duration(tc.interval) * time.Second)}
			page, err := client.Read(t.Context(), "9", req)
			if err != nil {
				t.Fatal(err)
			}
			want := start.Add(1000 * time.Duration(tc.interval) * time.Second)
			if page.NextFrom == nil || !page.NextFrom.Equal(want) || !page.PageTo.Add(tc.gap).Equal(want) {
				t.Fatalf("unexpected page boundary: %+v", page)
			}
			req.PageFrom = *page.NextFrom
			last, err := client.Read(t.Context(), "9", req)
			if err != nil || last.NextFrom != nil || !last.PageFrom.Equal(want) || !last.PageTo.Equal(req.To) {
				t.Fatalf("unexpected last page: %+v %v", last, err)
			}
		})
	}
}
