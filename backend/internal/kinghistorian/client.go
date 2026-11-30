package kinghistorian

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	businessUser = 2
	browserFUID  = "1879048192"
	loginPath    = "/api/v1/wellinos/loginsvcuserbyrole"
	logoutPath   = "/api/v1/wellinos/loginout"
	queryPath    = "/api/v1/query"
)

type gateway struct {
	base          *url.URL
	http          *http.Client
	port          int
	clientNumber  json.RawMessage
	responseLimit int64
}

type envelope struct {
	Header gatewayHeader `json:"header"`
	Data   any           `json:"data,omitempty"`
}

type gatewayHeader struct {
	ClientNumber json.RawMessage `json:"clientNumber"`
	CommandID    int             `json:"commandID"`
	ServiceType  int             `json:"serviceType"`
	UserType     int             `json:"usertype"`
	FUID         string          `json:"fuid"`
	DataType     int             `json:"dataType,omitempty"`
}

type gatewayReply struct {
	Ret          *int            `json:"ret"`
	ClientNumber json.RawMessage `json:"clientNumber"`
	Output       json.RawMessage `json:"output"`
}

func newGateway(address string, timeout time.Duration) (*gateway, error) {
	base, err := url.Parse(address)
	if err != nil || base.Hostname() == "" || (base.Scheme != "http" && base.Scheme != "https") ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" ||
		(base.Path != "" && base.Path != "/") {
		return nil, fmt.Errorf("请设置有效的 KH_URL 或 --url，例如 http://192.0.2.10:8686")
	}
	port := 80
	if base.Scheme == "https" {
		port = 443
	}
	if base.Port() != "" {
		port, err = strconv.Atoi(base.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("网关端口超出范围")
		}
	}
	return &gateway{
		base:          base,
		port:          port,
		responseLimit: 32 << 20,
		http: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (g *gateway) header(command, service, dataType int) gatewayHeader {
	return gatewayHeader{g.clientNumber, command, service, businessUser, browserFUID, dataType}
}

func (g *gateway) login(ctx context.Context, user, password string) error {
	hash := sha256.Sum256([]byte(password))
	header := g.header(598017, 11, 0)
	header.ClientNumber = json.RawMessage("0")
	var reply gatewayReply
	err := g.post(ctx, loginPath, envelope{header, map[string]any{
		"userInfo": map[string]any{
			"userName": user,
			"passWord": base64.StdEncoding.EncodeToString(hash[:]),
			"usertype": businessUser,
		},
		"cloudIP":           g.base.Hostname(),
		"port":              g.port,
		"isnextnotpasswd":   true,
		"loginProtocolType": 0,
	}}, &reply)
	if err != nil {
		return err
	}
	if reply.Ret == nil {
		return fmt.Errorf("登录响应缺少状态码")
	}
	if *reply.Ret != 0 {
		return fmt.Errorf("KH 登录失败，错误码 %d", *reply.Ret)
	}
	id, err := strconv.ParseUint(strings.Trim(string(reply.ClientNumber), `"`), 10, 64)
	if err != nil || id == 0 {
		return fmt.Errorf("登录响应缺少有效的 clientNumber")
	}
	g.clientNumber = reply.ClientNumber
	return nil
}

func (g *gateway) logout(ctx context.Context) error {
	var reply gatewayReply
	err := g.post(ctx, logoutPath, envelope{Header: g.header(598023, 11, 0)}, &reply)
	if err == nil && reply.Ret != nil && *reply.Ret != 0 {
		return fmt.Errorf("KH 退出失败，错误码 %d", *reply.Ret)
	}
	return err
}

func (g *gateway) query(ctx context.Context, dataType int, input dictionary) ([][]record, error) {
	var reply gatewayReply
	err := g.post(ctx, queryPath, envelope{
		Header: g.header(516, 3, dataType),
		Data: map[string]dictionary{
			"param": dict(integer("type", dataType), integer("cloudid", 0)),
			"input": input,
		},
	}, &reply)
	if err != nil {
		return nil, err
	}
	if reply.Ret != nil && *reply.Ret != 0 {
		return nil, gatewayError(*reply.Ret)
	}
	if len(reply.Output) == 0 || string(reply.Output) == "null" {
		return nil, fmt.Errorf("查询响应缺少 output")
	}
	return readGroups(reply.Output)
}

type gatewayError int

func (e gatewayError) Error() string {
	return fmt.Sprintf("KingHistorian 查询失败，错误码 %d", e)
}

func (g *gateway) post(ctx context.Context, path string, payload envelope, out *gatewayReply) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	target := *g.base
	target.Path = path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	// The bundled Web API sends a JSON string through fetch without setting a custom media type.
	req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	resp, err := g.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s 返回 HTTP %d", path, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, g.responseLimit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > g.responseLimit {
		return fmt.Errorf("响应超过 %d MiB，请缩小测点或时间范围", g.responseLimit>>20)
	}
	var response struct {
		Data *gatewayReply `json:"data"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return fmt.Errorf("%s 响应 JSON 解析失败: %w", path, err)
	}
	if response.Data == nil {
		return fmt.Errorf("%s 响应缺少 data", path)
	}
	*out = *response.Data
	return nil
}
