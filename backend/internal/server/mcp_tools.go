package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"github.com/YufeiSun5/universal-hmi/backend/internal/acquisition"
	"github.com/YufeiSun5/universal-hmi/backend/internal/analysis"
	"github.com/YufeiSun5/universal-hmi/backend/internal/points"
	"github.com/YufeiSun5/universal-hmi/backend/internal/process"
	rt "github.com/YufeiSun5/universal-hmi/backend/internal/runtime"
)

// MCPToolInfo is an auditable transport inventory, not a general HTTP proxy.
// Every supported business API operation has an explicit entry here.
type MCPToolInfo struct {
	Name   string `json:"name"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Write  bool   `json:"write"`
}
type mcpTool struct {
	MCPToolInfo
	description string
	schema      *mcpSchema
	bodyKey     string
	query       []string
	upload      bool
	download    bool
}

func MCPToolInventory() []MCPToolInfo {
	tools := mcpTools()
	result := make([]MCPToolInfo, 0, len(tools))
	for _, tool := range tools {
		result = append(result, tool.MCPToolInfo)
	}
	return result
}
func (t mcpTool) definition() map[string]any {
	return map[string]any{"name": t.Name, "description": t.description, "inputSchema": t.schema,
		"annotations": map[string]any{"readOnlyHint": !t.Write, "destructiveHint": t.Write, "openWorldHint": t.Write}}
}
func mcpTools() []mcpTool {
	empty := mcpObject(map[string]*mcpSchema{})
	id := mcpString(256)
	id.MinLength = 1
	idOnly := mcpObject(map[string]*mcpSchema{"id": id}, "id")
	station := mcpString(128)
	stationOnly := mcpObject(map[string]*mcpSchema{"station": station})
	point := mcpTyped(points.CreateInput{}, "station", "name", "data_type", "source_type")
	point.Properties["station"] = station
	point.Properties["name"] = mcpString(256)
	point.Properties["inputs"] = mcpArray(mcpString(256), 0, 64)
	mqttSource := mcpTyped(acquisition.Source{}, "id", "name", "broker", "topic", "protocol")
	mqttSource.Properties["protocol"] = mcpEnum("generic", "kep", "kingio")
	opcuaSource := mcpTyped(acquisition.Source{}, "id", "name", "endpoint", "protocol")
	opcuaSource.Properties["protocol"] = mcpEnum("opcua")
	source := &mcpSchema{OneOf: []*mcpSchema{mqttSource, opcuaSource}}
	policy := mcpTyped(rt.Policy{}, "enabled", "interval_ms", "retention_days")
	policy.Properties["interval_ms"] = mcpInt(200, 3600000)
	policy.Properties["retention_days"] = mcpInt(1, 3650)
	policy.Properties["station"] = station
	condition := mcpTyped(rt.Condition{}, "point_id", "op", "value")
	condition.Properties["op"] = mcpEnum(">", ">=", "<", "<=", "==", "!=")
	action := &mcpSchema{OneOf: []*mcpSchema{
		mcpObject(map[string]*mcpSchema{"type": mcpEnum("write"), "point_id": id, "value": mcpNumber()}, "type", "point_id", "value"),
		mcpObject(map[string]*mcpSchema{"type": mcpEnum("snapshot", "storage_start", "storage_stop"), "point_id": mcpString(256), "value": mcpNumber()}, "type"),
	}}
	rule := mcpTyped(rt.Rule{}, "id", "name", "enabled", "logic", "conditions", "hold_ms", "cooldown_ms", "trigger", "actions")
	rule.Properties["station"] = station
	rule.Properties["logic"] = mcpEnum("and", "or")
	rule.Properties["conditions"] = mcpArray(condition, 1, 32)
	rule.Properties["actions"] = mcpArray(action, 1, 16)
	rule.Properties["hold_ms"] = mcpInt(0, 3600000)
	rule.Properties["cooldown_ms"] = mcpInt(200, 86400000)
	rule.Properties["trigger"] = mcpEnum("rising", "periodic", "recovery")
	mapping := mcpTyped(analysis.Mapping{}, "session_id", "sheet", "time_column", "value_column", "header", "station", "name")
	mapping.Properties["time_column"] = mcpInt(0, 99)
	mapping.Properties["value_column"] = mcpInt(0, 99)
	mapping.Properties["station"] = station
	filterProperties := map[string]*mcpSchema{
		"point_id": mcpString(256), "station": station, "quality": mcpString(64),
		"from": mcpInt(0, 9007199254740991), "to": mcpInt(0, 9007199254740991),
		"before": mcpInt(-1, 9007199254740991), "after": mcpInt(0, 9007199254740991),
		"limit": mcpInt(1, 5000), "offset": mcpInt(0, 9007199254740991), "min": mcpNumber(), "max": mcpNumber(),
	}
	filterKeys := []string{"point_id", "station", "quality", "from", "to", "before", "after", "limit", "offset", "min", "max"}
	exportProperties := map[string]*mcpSchema{}
	for key, schema := range filterProperties {
		exportProperties[key] = schema
	}
	exportProperties["format"] = mcpEnum("csv", "xlsx")
	tools := []mcpTool{}
	add := func(name, method, path, description string, write bool, schema *mcpSchema, bodyKey string, query ...string) {
		tools = append(tools, mcpTool{MCPToolInfo: MCPToolInfo{name, method, path, write}, description: description, schema: schema, bodyKey: bodyKey, query: query})
	}
	add("health_get", "GET", "/health", "Read service health and supported capabilities.", false, empty, "")
	add("stations_list", "GET", "/api/v1/stations", "List visible station identities, including empty stations.", false, empty, "")
	add("station_create", "POST", "/api/v1/stations", "Create an empty station without creating points or activating acquisition.", true, mcpObject(map[string]*mcpSchema{"name": mcpString(256)}, "name"), "$")
	node := mcpTyped(process.Node{}, "id", "kind", "x", "y", "width", "height", "color", "fill", "stroke_width", "font_size")
	node.Properties["points"] = mcpArray(mcpTyped(process.Position{}, "x", "y"), 0, 256)
	assets := &mcpSchema{Type: "object", MaxProperties: 64, AdditionalProperties: mcpTyped(process.Asset{}, "name", "mime", "data")}
	gisBindings := &mcpSchema{Type: "object", MaxProperties: 32, AdditionalProperties: mcpString(96)}
	gisFields := mcpArray(mcpObject(map[string]*mcpSchema{"id": mcpString(96), "name": mcpString(256)}, "id", "name"), 0, 32)
	gisStation := mcpObject(map[string]*mcpSchema{
		"id": mcpString(96), "name": mcpString(256), "longitude": mcpNumber(), "latitude": mcpNumber(),
		"target_screen_id": mcpString(96),
		"bindings":         gisBindings,
		"fields":           gisFields,
		"zones": mcpArray(mcpObject(map[string]*mcpSchema{
			"id": mcpString(96), "name": mcpString(256), "bindings": gisBindings, "fields": gisFields,
		}, "id", "name"), 0, 16),
	}, "id", "name", "longitude", "latitude")
	screen := mcpObject(map[string]*mcpSchema{
		"schema_version": mcpInt(1, 1), "id": mcpString(96), "revision": mcpInt(0, 9007199254740990),
		"kind": mcpString(16), "name": mcpString(256), "station": mcpString(256), "width": mcpNumber(), "height": mcpNumber(),
		"nodes": mcpArray(node, 0, process.MaxNodes), "assets": assets,
		"background": &mcpSchema{OneOf: []*mcpSchema{
			mcpObject(map[string]*mcpSchema{"type": mcpEnum("solid"), "color": mcpString(7), "opacity": &mcpSchema{Type: "number", Minimum: floatPointer(0), Maximum: floatPointer(1)}}, "type", "color", "opacity"),
			mcpObject(map[string]*mcpSchema{"type": mcpEnum("linear"), "color": mcpString(7), "opacity": &mcpSchema{Type: "number", Minimum: floatPointer(0), Maximum: floatPointer(1)}, "end_color": mcpString(7), "angle": &mcpSchema{Type: "number", Minimum: floatPointer(0), Maximum: floatPointer(360)}}, "type", "color", "opacity", "end_color", "angle"),
			mcpObject(map[string]*mcpSchema{"type": mcpEnum("image"), "color": mcpString(7), "opacity": &mcpSchema{Type: "number", Minimum: floatPointer(0), Maximum: floatPointer(1)}, "image": mcpString(96), "fit": mcpEnum("cover", "contain", "fill")}, "type", "color", "opacity", "image", "fit"),
		}},
		"template_id": mcpString(96), "template_revision": mcpInt(1, 9007199254740990),
		"bindings": &mcpSchema{Type: "object", MaxProperties: process.MaxNodes, AdditionalProperties: mcpTyped(process.ElementBinding{})},
		"gis":      mcpObject(map[string]*mcpSchema{"stations": mcpArray(gisStation, 0, 100)}, "stations"),
	}, "schema_version", "id", "revision", "name", "station", "width", "height", "nodes", "assets")
	add("screens_list", "GET", "/api/v1/screens", "List process or GIS screens in an exact station scope, or all scopes when all=true. Empty station selects public screens.", false, mcpObject(map[string]*mcpSchema{"station": mcpString(256), "all": {Type: "boolean"}}), "", "station", "all")
	var menuNode *mcpSchema
	for depth := 4; depth >= 1; depth-- {
		properties := map[string]*mcpSchema{"id": mcpString(80), "label": mcpString(256), "screen_id": mcpString(96), "children": mcpArray(mcpObject(map[string]*mcpSchema{}), 0, 0)}
		if menuNode != nil {
			properties["children"] = mcpArray(menuNode, 0, 256)
		}
		menuNode = mcpObject(properties, "id", "label")
	}
	menu := mcpObject(map[string]*mcpSchema{"revision": mcpInt(0, 9007199254740990), "enabled": {Type: "boolean"}, "nodes": mcpArray(menuNode, 0, 256)}, "revision", "enabled", "nodes")
	add("navigation_get", "GET", "/api/v1/navigation", "Read presentation menu configuration. Groups do not change station ownership.", false, empty, "")
	add("navigation_save", "PUT", "/api/v1/navigation", "Save ordered presentation menus at the current revision, up to four levels and 256 entries. Targets reference saved screens.", true, mcpObject(map[string]*mcpSchema{"navigation": menu}, "navigation"), "navigation")
	material := mcpTyped(process.Material{}, "schema_version", "id", "revision", "name", "category", "asset")
	material.Properties["asset"] = mcpTyped(process.Asset{}, "name", "mime", "data")
	add("process_materials_list", "GET", "/api/v1/process-materials", "List workspace-wide uploaded artwork metadata, available to every station.", false, empty, "")
	add("process_material_get", "GET", "/api/v1/process-materials/{id}", "Read uploaded PNG/JPEG original bytes and decoded dimensions; PNG alpha is preserved.", false, idOnly, "")
	add("process_material_save", "PUT", "/api/v1/process-materials/{id}", "Save reusable artwork at the current revision. Screens contain independent embedded copies.", true, mcpObject(map[string]*mcpSchema{"id": id, "material": material}, "id", "material"), "material")
	add("process_material_delete", "DELETE", "/api/v1/process-materials/{id}", "Delete library artwork at the current revision; embedded copies in screens are unaffected.", true, mcpObject(map[string]*mcpSchema{"id": id, "revision": mcpInt(1, 9007199254740991)}, "id", "revision"), "", "revision")
	add("screen_get", "GET", "/api/v1/screens/{id}", "Read a process-screen document including embedded PNG/JPEG images and stable point-ID bindings.", false, idOnly, "")
	add("screen_save", "PUT", "/api/v1/screens/{id}", "Save a process screen with optimistic revision control. This only changes visualization documents, never acquisition configuration or physical control.", true, mcpObject(map[string]*mcpSchema{"id": id, "screen": screen}, "id", "screen"), "screen")
	add("screen_delete", "DELETE", "/api/v1/screens/{id}", "Delete a process screen only at the specified current revision.", true, mcpObject(map[string]*mcpSchema{"id": id, "revision": mcpInt(1, 9007199254740991)}, "id", "revision"), "", "revision")
	add("points_list", "GET", "/api/v1/points", "List saved point definitions, including scaling and offsets. Saved definitions are separate from the active runtime version.", false, empty, "")
	add("points_create", "POST", "/api/v1/points", "Save one point definition with scaling, offset, write target or bounded virtual expression. Call configuration_apply separately to activate it.", true, point, "$")
	add("points_update", "PUT", "/api/v1/points/{id}", "Replace a saved point definition, including scale_factor and offset. Does not activate it or rewrite frozen history.", true, mcpObject(map[string]*mcpSchema{"id": id, "point": point}, "id", "point"), "point")
	add("points_delete", "DELETE", "/api/v1/points/{id}", "Delete a saved point definition. Apply configuration separately; historical samples retain their original semantics.", true, idOnly, "")
	add("points_create_batch", "POST", "/api/v1/points/batch", "Validate and atomically save up to 20000 point definitions. Does not activate the saved configuration.", true, mcpObject(map[string]*mcpSchema{"items": mcpArray(point, 1, points.MaxDefinitions)}, "items"), "$")
	add("configuration_apply", "POST", "/api/v1/apply", "Validate saved points and virtual dependencies, then activate a new runtime version. Does not connect sources.", true, empty, "")
	add("runtime_get", "GET", "/api/v1/runtime", "Read active configuration/version, normalized samples, source states, rules, storage state and bounded queue diagnostics.", false, empty, "")
	add("point_sample", "POST", "/api/v1/points/{id}/sample", "Supply a manual point raw sample through the same runtime conversion and quality pipeline as HTTP.", true, mcpObject(map[string]*mcpSchema{"id": id, "sample": mcpObject(map[string]*mcpSchema{"value": {OneOf: []*mcpSchema{mcpNumber(), {Type: "boolean"}, mcpString(4096)}}}, "value")}, "id", "sample"), "sample")
	add("point_write_capability", "GET", "/api/v1/points/{id}/write-capability", "Check supported physical numeric writes, engineering range, encoding and rejection reasons before requesting control.", false, idOnly, "")
	add("point_write", "POST", "/api/v1/write", "Request a controlled engineering-value write using an explicit command ID and active version. Reuse the same ID to reconcile; never automatically retry unknown outcomes. Publication, ACK and readback are separate states.", true, mcpObject(map[string]*mcpSchema{"command_id": mcpString(128), "point_id": id, "value": mcpNumber(), "version": mcpString(256)}, "command_id", "point_id", "value", "version"), "$")
	add("command_get", "GET", "/api/v1/commands/{id}", "Reconcile one command's publication, device acknowledgement and fresh physical readback without replaying it.", false, idOnly, "")
	add("sources_save", "PUT", "/api/v1/sources", "Replace configured MQTT and OPC UA sources (max 32). Does not connect automatically. Credentials are not accepted in these source DTOs.", true, mcpObject(map[string]*mcpSchema{"items": mcpArray(source, 0, 32)}, "items"), "$")
	add("source_connect", "POST", "/api/v1/sources/{id}/connect", "Explicitly connect an already configured source. This contacts its configured endpoint.", true, idOnly, "")
	add("source_opcua_scan", "POST", "/api/v1/sources/{id}/scan", "Browse variables on a saved OPC UA endpoint in a temporary read-only session, then read candidates with source_discovery.", true, idOnly, "")
	add("source_disconnect", "POST", "/api/v1/sources/{id}/disconnect", "Disconnect one configured source; quality will reflect loss of fresh data.", true, idOnly, "")
	add("source_discovery", "GET", "/api/v1/sources/{id}/discovery", "Read the observed MQTT variables or OPC UA scan results for this source. Types are inferred from values.", false, mcpObject(map[string]*mcpSchema{"id": id, "q": mcpString(256), "offset": mcpInt(0, 20000), "limit": mcpInt(1, 500)}, "id"), "", "q", "offset", "limit")
	add("storage_get", "GET", "/api/v1/storage", "Read the selected station's independent storage policy; omitted station selects global scope.", false, stationOnly, "", "station")
	add("storage_save", "PUT", "/api/v1/storage", "Save independent storage cadence, changed-only mode, retention and selected points. Enabling storage is independent of UI or a detection session.", true, mcpObject(map[string]*mcpSchema{"station": station, "policy": policy}, "policy"), "policy", "station")
	add("storage_snapshot", "POST", "/api/v1/snapshot", "Persist a one-time snapshot in the explicit station or global scope, preserving source/receive timestamps and active scaling semantics.", true, stationOnly, "", "station")
	add("history_query", "GET", "/api/v1/history", "Query bounded frozen history with station/point/time/value/quality filters and whole-filter statistics. Preserve returned boundary in before for consistent subsequent pages and exports.", false, mcpObject(filterProperties), "", filterKeys...)
	add("history_catalog", "GET", "/api/v1/history/catalog", "List historical point/station identities, including imported data and earlier station membership, with a bounded limit and truncation indicator.", false, mcpObject(map[string]*mcpSchema{"station": station, "limit": mcpInt(1, 20000)}), "", "station", "limit")
	add("rules_save", "PUT", "/api/v1/rules", "Replace up to 200 declarative rules. Each has up to 32 AND/OR conditions and 16 controlled write/snapshot/storage actions; enabled rules can execute. No arbitrary script, shell, database or filesystem access. Multi-actions can partially succeed; inspect executions.", true, mcpObject(map[string]*mcpSchema{"items": mcpArray(rule, 0, 200)}, "items"), "$")
	add("rule_preview", "POST", "/api/v1/rules/preview", "Validate and evaluate a declarative rule against current runtime samples without saving, enabling or executing any action. Missing/bad/stale inputs remain unknown.", false, rule, "$")
	add("executions_list", "GET", "/api/v1/executions", "Read bounded rule execution records and per-step results, including partial failures.", false, empty, "")
	add("import_upload", "POST", "/api/v1/import/upload", "Upload CSV/XLSX bytes as strict base64 (max 8384512 decoded bytes). Returns an expiring session and sheet previews. This only stages data; map/preview and commit separately. Never reads a caller-supplied path.", true, mcpObject(map[string]*mcpSchema{"filename": mcpString(256), "data_base64": mcpString(base64.StdEncoding.EncodedLen(MaxMCPUploadBytes))}, "filename", "data_base64"), "")
	tools[len(tools)-1].upload = true
	add("import_preview", "POST", "/api/v1/import/preview", "Preview and validate a staged CSV/XLSX sheet mapping without storing historical samples. Column indexes are zero-based.", false, mapping, "$")
	add("import_commit", "POST", "/api/v1/import/commit", "Validate and idempotently commit a staged CSV/XLSX mapping to frozen history. Invalid rows block the commit; it does not create acquisition points.", true, mapping, "$")
	add("export_create", "POST", "/api/v1/export", "Queue a bounded CSV/XLSX export using the exact history filters and frozen before boundary. Queueing is not file completion; poll jobs_list then export_download.", true, mcpObject(exportProperties, "format"), "", append(filterKeys, "format")...)
	add("jobs_list", "GET", "/api/v1/jobs", "List up to 64 export jobs and their queued/running/completed/failed/cancelled states.", false, empty, "")
	add("job_cancel", "POST", "/api/v1/jobs/{id}/cancel", "Request cancellation of an export job; inspect its state to distinguish queued cancellation from completion.", true, idOnly, "")
	add("job_delete", "DELETE", "/api/v1/jobs/{id}", "Remove one export job and its generated file using the existing file-job service.", true, idOnly, "")
	add("export_download", "GET", "/api/v1/jobs/{id}/file", "Read up to 1 MiB from a completed export as base64. Start offset=0 and follow next_offset until eof; only generated job files are accessible.", false, mcpObject(map[string]*mcpSchema{"id": id, "offset": mcpInt(0, 9007199254740991), "max_bytes": mcpInt(1, MaxMCPDownloadBytes)}, "id"), "")
	tools[len(tools)-1].download = true
	return tools
}

func (t mcpTool) request(parent *http.Request, args map[string]any) (*http.Request, error) {
	path := t.Path
	if strings.Contains(path, "{id}") {
		id := args["id"].(string)
		if id == "." || id == ".." || strings.ContainsRune(id, 0) {
			return nil, fmt.Errorf("invalid identity")
		}
		path = strings.Replace(path, "{id}", url.PathEscape(id), 1)
	}
	query := url.Values{}
	for _, key := range t.query {
		if value, ok := args[key]; ok {
			query.Set(key, mcpQueryValue(value))
		}
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var body []byte
	contentType := "application/json"
	if t.upload {
		filename := args["filename"].(string)
		if filename == "" || strings.ContainsAny(filename, "/\\\r\n\x00") || (!strings.HasSuffix(strings.ToLower(filename), ".csv") && !strings.HasSuffix(strings.ToLower(filename), ".xlsx")) {
			return nil, fmt.Errorf("filename must be a simple .csv or .xlsx name")
		}
		encoded := args["data_base64"].(string)
		if strings.ContainsAny(encoded, "\r\n") {
			return nil, fmt.Errorf("data_base64 must use unbroken standard base64")
		}
		data, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil || len(data) == 0 || len(data) > MaxMCPUploadBytes {
			return nil, fmt.Errorf("invalid base64 or decoded upload size")
		}
		var buffer bytes.Buffer
		writer := multipart.NewWriter(&buffer)
		part, err := writer.CreateFormFile("file", filename)
		if err != nil {
			return nil, err
		}
		if _, err = part.Write(data); err != nil {
			return nil, err
		}
		if err = writer.Close(); err != nil {
			return nil, err
		}
		body = buffer.Bytes()
		contentType = writer.FormDataContentType()
	} else if t.bodyKey != "" {
		value := any(args)
		if t.bodyKey != "$" {
			value = args[t.bodyKey]
		}
		var err error
		body, err = json.Marshal(value)
		if err != nil {
			return nil, err
		}
	}
	request, err := http.NewRequestWithContext(parent.Context(), t.Method, path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Host = parent.Host
	request.TLS = parent.TLS // preserve the verified HTTPS origin for shared HTTP guards
	request.RemoteAddr = parent.RemoteAddr
	request.Header = parent.Header.Clone()
	// Never forward client-controlled range or conditional headers into the
	// internally dispatched operation, or JSON-RPC headers as API content headers.
	for _, key := range []string{"Range", "If-Range", "If-Modified-Since", "If-Unmodified-Since", "If-Match", "If-None-Match", "Content-Length", "Content-Type", "Accept", "MCP-Protocol-Version", "MCP-Session-Id"} {
		request.Header.Del(key)
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Accept", "application/json")
	if t.download {
		size := mcpInteger(args["max_bytes"])
		if size == 0 {
			size = MaxMCPDownloadBytes
		}
		offset := mcpInteger(args["offset"])
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+size-1))
	}
	return request, nil
}

func floatPointer(value float64) *float64 { return &value }
