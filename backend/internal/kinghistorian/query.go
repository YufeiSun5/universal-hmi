package kinghistorian

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	gateway   *gateway
	user      string
	password  string
	project   entry
	slot      chan struct{}
	tags      []Tag
	tagsUntil time.Time
}

func New(address, user, password, projectID, projectGUID string) (*Client, error) {
	id, err := strconv.ParseUint(projectID, 10, 64)
	if err != nil || id == 0 || strings.TrimSpace(projectGUID) == "" || user == "" || password == "" {
		return nil, fmt.Errorf("KingHistorian 需要只读账号和完整工程标识")
	}
	g, err := newGateway(address, 8*time.Second)
	if err != nil {
		return nil, err
	}
	space := dictField("fuspacetimeid", dict(str("version", ""), uint64Field("id", strconv.FormatUint(id, 10)),
		str("name", ""), str("guid", projectGUID), integer("type", 0)))
	return &Client{gateway: g, user: user, password: password, project: space, slot: make(chan struct{}, 1)}, nil
}

func (c *Client) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
		if len(c.gateway.clientNumber) != 0 {
			_ = c.gateway.logout(ctx)
			c.gateway.clientNumber = nil
		}
	case <-ctx.Done():
	}
}

type Request struct {
	PointID  string    `json:"point_id"`
	Mode     string    `json:"mode"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Interval int       `json:"interval_seconds"`
	Quality  string    `json:"quality"`
	Minimum  *float64  `json:"minimum"`
	Maximum  *float64  `json:"maximum"`
	PageFrom time.Time `json:"page_from"`
}

type Row struct {
	Time    time.Time `json:"time"`
	Value   any       `json:"value"`
	Quality *int      `json:"quality,omitempty"`
	Version any       `json:"version,omitempty"`
}

type Series struct {
	Name string `json:"name"`
	Rows []Row  `json:"rows"`
}

type Result struct {
	Series    []Series   `json:"series"`
	Truncated bool       `json:"truncated"`
	NextFrom  *time.Time `json:"next_from,omitempty"`
	PageFrom  *time.Time `json:"page_from,omitempty"`
	PageTo    *time.Time `json:"page_to,omitempty"`
}

const rowsLimit = 1000

var aggregations = []string{"max", "min", "avg", "count", "sum", "range"}

func (c *Client) Read(ctx context.Context, tag string, req Request) (Result, error) {
	start, to := req.From.UTC().Truncate(time.Millisecond), req.To.UTC().Truncate(time.Millisecond)
	if start.IsZero() || !to.After(start) || to.Sub(start) > 31*24*time.Hour {
		return Result{}, fmt.Errorf("请选择有效时间范围，最多 31 天")
	}
	from := start
	if !req.PageFrom.IsZero() {
		from = req.PageFrom.UTC().Truncate(time.Millisecond)
		if from.Before(start) || from.After(to) {
			return Result{}, fmt.Errorf("历史续页起点超出查询时间范围")
		}
	}
	end := to
	var next time.Time
	if req.Interval >= 1 && req.Interval <= 86400 {
		interval := time.Duration(req.Interval) * time.Second
		switch req.Mode {
		case "step":
			if from.Sub(start)%interval != 0 {
				return Result{}, fmt.Errorf("步进续页起点须对齐采样间隔")
			}
			boundary := from.Add(rowsLimit * interval)
			if !boundary.After(to) {
				next = boundary
				end = boundary.Add(-interval)
			}
		case "stats":
			// Keep calendar-aligned groups whole across page boundaries.
			if !from.Equal(start) && !from.Equal(from.Truncate(interval)) {
				return Result{}, fmt.Errorf("统计续页起点须对齐统计周期")
			}
			boundary := from.Truncate(interval).Add(rowsLimit * interval)
			if !boundary.After(to) {
				next = boundary
				end = boundary.Add(-time.Millisecond)
			}
		}
	}
	for {
		conditions, names, err := conditionsFor(tag, req, from, end)
		if err != nil {
			return Result{}, err
		}
		groups, err := c.query(ctx, 3102, conditions)
		if err != nil {
			return Result{}, err
		}
		result, err := normalizeResult(req.Mode, names, groups, from, end)
		if err != nil {
			return Result{}, err
		}
		fullHistoryPage := req.Mode == "history" && len(result.Series[0].Rows) >= rowsLimit
		if !result.Truncated && !fullHistoryPage {
			if !next.IsZero() {
				result.NextFrom = &next
			}
			result.PageFrom, result.PageTo = &from, &end
			return result, nil
		}
		// A truncated gateway response may arrive out of order. Requery a
		// smaller complete interval before exposing any records from this page.
		if req.Mode != "history" || !end.After(from) {
			return Result{}, fmt.Errorf("KingHistorian 在单个采样时段内返回的数据超过分页容量")
		}
		end = from.Add((end.Sub(from) / 2).Truncate(time.Millisecond))
		next = end.Add(time.Millisecond)
	}
}

func (c *Client) query(ctx context.Context, dataType int, conditions []dictionary) ([][]record, error) {
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return c.queryLocked(ctx, dataType, conditions)
}

func (c *Client) queryLocked(ctx context.Context, dataType int, conditions []dictionary) ([][]record, error) {
	if len(c.gateway.clientNumber) == 0 {
		if err := c.gateway.login(ctx, c.user, c.password); err != nil {
			return nil, err
		}
	}
	groups, err := c.gateway.query(ctx, dataType, dict(c.project, dictsField("conditions", conditions...)))
	if err != nil {
		var status gatewayError
		if errors.As(err, &status) {
			logoutCtx, cancel := context.WithTimeout(ctx, time.Second)
			_ = c.gateway.logout(logoutCtx)
			cancel()
			c.gateway.clientNumber = nil
		}
		return nil, err
	}
	return groups, nil
}

func conditionsFor(tag string, req Request, from, to time.Time) ([]dictionary, []string, error) {
	id, err := strconv.ParseUint(tag, 10, 64)
	if err != nil || id == 0 {
		return nil, nil, fmt.Errorf("无效的 KingHistorian 测点 ID")
	}
	start, end := dateField("starttime", from), dateField("endtime", to)
	object := dictField("objectcondition", dict(idsField("ids", tag)))
	if req.Mode != "history" && (req.Quality != "" && req.Quality != "all" || req.Minimum != nil || req.Maximum != nil) {
		return nil, nil, fmt.Errorf("数值与质量筛选用于历史明细")
	}
	switch req.Mode {
	case "history":
		filter, err := historyFilter(req)
		if err != nil {
			return nil, nil, err
		}
		record := dictField("recordcondition", dict(integer("mode", 53), start, end, integer("version", 0), str("filter", filter)))
		fields := stringsField("returnfields", "$value", "$qualitystamp", "$timestamp", "$objectid", "$version")
		return []dictionary{dict(integer("mode", 51), object, record, fields, integer("limit", rowsLimit+1))}, []string{"history"}, nil
	case "step":
		if req.Interval < 1 || req.Interval > 86400 {
			return nil, nil, fmt.Errorf("步进间隔须为 1 至 86400 秒")
		}
		return []dictionary{dict(integer("cmdcode", 32), idsField("objectids", tag), start, end, integer("interval", req.Interval*1000))}, []string{"step"}, nil
	case "stats":
		if req.Interval < 60 || req.Interval > 86400 || req.Interval%60 != 0 {
			return nil, nil, fmt.Errorf("统计周期须为 1 至 1440 整分钟")
		}
		group := dictField("grouptimeinterval", dict(integer("interval", req.Interval/60), integer("timeunit", 7)))
		record := dictField("recordcondition", dict(integer("mode", 53), start, end))
		conditions := make([]dictionary, 0, len(aggregations))
		for i := range aggregations {
			aggregate := dict(str("field", "$value"), integer("mode", i+1), str("asname", "staticKHQuery"))
			conditions = append(conditions, dict(integer("mode", 51), object, record,
				stringsField("returnfields", "$objectid", "statickhquery", "$time"), group, dictsField("aggregates", aggregate)))
		}
		return conditions, aggregations, nil
	default:
		return nil, nil, fmt.Errorf("请选择历史明细、步进采样或分时统计")
	}
}

func historyFilter(req Request) (string, error) {
	var clauses []string
	switch req.Quality {
	case "", "all":
	case "good":
		clauses = append(clauses, "($qualitystamp==3||$qualitystamp==192)")
	case "other":
		clauses = append(clauses, "$qualitystamp!=3", "$qualitystamp!=192")
	default:
		return "", fmt.Errorf("无效质量筛选")
	}
	for _, bound := range []struct {
		op string
		v  *float64
	}{{">=", req.Minimum}, {"<=", req.Maximum}} {
		if bound.v != nil {
			if math.IsNaN(*bound.v) || math.IsInf(*bound.v, 0) {
				return "", fmt.Errorf("筛选边界必须为有限数值")
			}
			clauses = append(clauses, "$value"+bound.op+strconv.FormatFloat(*bound.v, 'f', -1, 64))
		}
	}
	if req.Minimum != nil && req.Maximum != nil && *req.Minimum > *req.Maximum {
		return "", fmt.Errorf("数值下限大于上限")
	}
	return strings.Join(clauses, "&&"), nil
}

func readGroups(output json.RawMessage) ([][]record, error) {
	fields, err := readDictionary(output)
	if err != nil {
		return nil, fmt.Errorf("KingHistorian 响应格式无效: %w", err)
	}
	if code, ok := fields["ret"]; ok && fmt.Sprint(code) != "0" {
		if status, err := strconv.Atoi(fmt.Sprint(code)); err == nil {
			return nil, gatewayError(status)
		}
		return nil, fmt.Errorf("KingHistorian 查询状态无效")
	}
	switch values := fields["returndatas"].(type) {
	case [][]record:
		return values, nil
	case []record:
		return [][]record{values}, nil
	case []any:
		groups := make([][]record, 0, len(values))
		for _, value := range values {
			group, ok := value.([]record)
			if !ok {
				return nil, fmt.Errorf("KingHistorian 返回无法识别的数据组")
			}
			groups = append(groups, group)
		}
		return groups, nil
	default:
		return nil, fmt.Errorf("KingHistorian 返回缺少数据组")
	}
}

func normalizeResult(mode string, names []string, groups [][]record, from, to time.Time) (Result, error) {
	result := Result{Series: make([]Series, len(names))}
	if len(groups) != 0 && len(groups) != len(names) {
		return result, fmt.Errorf("KingHistorian 返回 %d 组，预期 %d 组", len(groups), len(names))
	}
	for i, name := range names {
		series := Series{Name: name, Rows: []Row{}}
		if i < len(groups) {
			for _, item := range groups[i] {
				row := Row{Value: item["$value"], Version: item["$version"]}
				if mode == "stats" {
					row.Time = parseTime(item["$time"])
					row.Value = item["statickhquery"]
				} else {
					row.Time = parseTime(item["$timestamp"])
					if quality, err := strconv.Atoi(fmt.Sprint(item["$qualitystamp"])); err == nil {
						row.Quality = &quality
					}
				}
				if row.Time.IsZero() || row.Time.Before(from) || row.Time.After(to) {
					return Result{}, fmt.Errorf("KingHistorian 返回缺失或越界的时间戳")
				}
				series.Rows = append(series.Rows, row)
			}
			sort.SliceStable(series.Rows, func(a, b int) bool { return series.Rows[a].Time.Before(series.Rows[b].Time) })
			if len(series.Rows) > rowsLimit {
				result.Truncated = true
				series.Rows = series.Rows[:rowsLimit]
			}
		}
		result.Series[i] = series
	}
	return result, nil
}

func parseTime(value any) time.Time {
	text := fmt.Sprint(value)
	if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
		return parsed.UTC()
	}
	if ticks, err := strconv.ParseUint(text, 10, 64); err == nil && ticks != 0 {
		return time.Unix(int64(ticks/10_000_000)-11_644_473_600, int64(ticks%10_000_000)*100).UTC()
	}
	return time.Time{}
}
