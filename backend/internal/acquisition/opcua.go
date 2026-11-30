package acquisition

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/gopcua/opcua"
	"github.com/gopcua/opcua/ua"
)

func ValidOPCUAEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	return err == nil && u.Scheme == "opc.tcp" && u.Hostname() != "" && u.Port() != "" &&
		u.User == nil && !u.ForceQuery && u.RawQuery == "" && u.Fragment == ""
}

func ValidateOPCUANodeID(path string) error {
	node, err := ua.ParseNodeID(path)
	if err != nil || node == nil || node.String() != path {
		return fmt.Errorf("invalid OPC UA NodeId %q (expected canonical form)", path)
	}
	return nil
}

// OPCUAStringIdentifier returns a name only for an address with a string NodeId.
func OPCUAStringIdentifier(path string) string {
	node, err := ua.ParseNodeID(path)
	if err == nil && node != nil && node.Type() == ua.NodeIDTypeString {
		return node.StringID()
	}
	return ""
}

type OPCUASession struct {
	client *opcua.Client
	source string
}

func OpenOPCUA(ctx context.Context, source Source) (*OPCUASession, error) {
	endpoints, err := opcua.GetEndpoints(ctx, source.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("OPC UA endpoint discovery: %w", err)
	}
	for _, endpoint := range endpoints {
		if endpoint.SecurityMode != ua.MessageSecurityModeNone || endpoint.SecurityPolicyURI != ua.SecurityPolicyURINone {
			continue
		}
		for _, token := range endpoint.UserIdentityTokens {
			if token.TokenType != ua.UserTokenTypeAnonymous {
				continue
			}
			client, err := opcua.NewClient(source.Endpoint, opcua.AuthAnonymous(),
				opcua.SecurityFromEndpoint(endpoint, ua.UserTokenTypeAnonymous),
				opcua.AutoReconnect(false), opcua.DialTimeout(5*time.Second), opcua.RequestTimeout(5*time.Second))
			if err != nil {
				return nil, err
			}
			session := &OPCUASession{client: client, source: source.ID}
			if err := client.Connect(ctx); err != nil {
				session.Close()
				return nil, fmt.Errorf("OPC UA session: %w", err)
			}
			return session, nil
		}
	}
	return nil, fmt.Errorf("OPC UA endpoint does not support anonymous None/None")
}

func (s *OPCUASession) Connected() bool { return s.client.State() == opcua.Connected }

func (s *OPCUASession) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.client.Close(ctx)
}

func (s *OPCUASession) Read(ctx context.Context, paths []string) ([]Raw, error) {
	nodes := make([]*ua.ReadValueID, 0, len(paths))
	for _, path := range paths {
		id, err := ua.ParseNodeID(path)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, &ua.ReadValueID{NodeID: id, AttributeID: ua.AttributeIDValue})
	}
	response, err := s.client.Read(ctx, &ua.ReadRequest{
		TimestampsToReturn: ua.TimestampsToReturnBoth, NodesToRead: nodes,
	})
	if err != nil {
		return nil, fmt.Errorf("OPC UA read: %w", err)
	}
	if len(response.Results) != len(paths) {
		return nil, fmt.Errorf("OPC UA read returned %d of %d results", len(response.Results), len(paths))
	}
	received := time.Now().UTC()
	rows := make([]Raw, 0, len(paths))
	for i, result := range response.Results {
		row := Raw{SourceID: s.source, Path: paths[i], Quality: "bad", ReceivedTime: received}
		if result != nil {
			row.Time = result.SourceTimestamp
			if row.Time.IsZero() {
				row.Time = result.ServerTimestamp
			}
			if result.Value != nil {
				switch value := result.Value.Value().(type) {
				case bool, string:
					row.Value = value
				case float32:
					row.Value = float64(value)
				case float64:
					row.Value = value
				case int8:
					row.Value = float64(value)
				case uint8:
					row.Value = float64(value)
				case int16:
					row.Value = float64(value)
				case uint16:
					row.Value = float64(value)
				case int32:
					row.Value = float64(value)
				case uint32:
					row.Value = float64(value)
				case int64:
					if value >= -9007199254740991 && value <= 9007199254740991 {
						row.Value = float64(value)
					}
				case uint64:
					if value <= 9007199254740991 {
						row.Value = float64(value)
					}
				}
			}
			if row.Value != nil && !row.Time.IsZero() && result.Status&0xC0000000 == 0 {
				row.Quality = "good"
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}
