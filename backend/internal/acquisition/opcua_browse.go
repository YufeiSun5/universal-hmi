package acquisition

import (
	"context"
	"fmt"

	"github.com/gopcua/opcua/id"
	"github.com/gopcua/opcua/ua"
)

type OPCUAVariable struct {
	NodeID     string
	Name       string
	BrowsePath string
}

// BrowseVariables follows the local address space from Objects. The caller
// owns this short-lived session, including any outstanding continuation points.
func (s *OPCUASession) BrowseVariables(ctx context.Context, limit int) ([]OPCUAVariable, bool, error) {
	type branch struct {
		id   *ua.NodeID
		path string
	}
	root := ua.NewNumericNodeID(0, id.ObjectsFolder)
	queue := []branch{{id: root}}
	seen := map[string]bool{root.String(): true, ua.NewNumericNodeID(0, id.Server).String(): true}
	variables := make([]OPCUAVariable, 0)
	for i := 0; i < len(queue); i++ {
		parent := queue[i]
		response, err := s.client.Browse(ctx, &ua.BrowseRequest{
			RequestedMaxReferencesPerNode: 128,
			NodesToBrowse: []*ua.BrowseDescription{{
				NodeID: parent.id, BrowseDirection: ua.BrowseDirectionForward,
				ReferenceTypeID: ua.NewNumericNodeID(0, id.HierarchicalReferences), IncludeSubtypes: true,
				NodeClassMask: uint32(ua.NodeClassObject | ua.NodeClassVariable), ResultMask: uint32(ua.BrowseResultMaskAll),
			}},
		})
		if err != nil {
			return nil, false, fmt.Errorf("browse %s: %w", parent.id, err)
		}
		results := response.Results
		for {
			if len(results) != 1 || results[0] == nil {
				return nil, false, fmt.Errorf("unexpected OPC UA browse result")
			}
			result := results[0]
			if result.StatusCode != ua.StatusOK {
				return nil, false, fmt.Errorf("browse %s: %w", parent.id, result.StatusCode)
			}
			for _, ref := range result.References {
				if ref == nil || ref.NodeID == nil || ref.NodeID.NodeID == nil || ref.NodeID.ServerIndex != 0 {
					continue
				}
				node := s.client.NodeFromExpandedNodeID(ref.NodeID).ID
				if node == nil || seen[node.String()] {
					continue
				}
				if len(seen) >= limit*4 {
					return variables, true, nil
				}
				key := node.String()
				seen[key] = true
				name := key
				if ref.BrowseName != nil && ref.BrowseName.Name != "" {
					name = ref.BrowseName.Name
				}
				if ref.DisplayName != nil && ref.DisplayName.Text != "" {
					name = ref.DisplayName.Text
				}
				browsePath := parent.path + "/" + name
				if ref.NodeClass == ua.NodeClassObject {
					queue = append(queue, branch{id: node, path: browsePath})
				}
				if ref.NodeClass == ua.NodeClassVariable && node.Namespace() != 0 && len(key) <= 1024 {
					if len(variables) == limit {
						return variables, true, nil
					}
					variables = append(variables, OPCUAVariable{key, name, browsePath})
				}
			}
			if len(result.ContinuationPoint) == 0 {
				break
			}
			next, err := s.client.BrowseNext(ctx, &ua.BrowseNextRequest{
				ContinuationPoints: [][]byte{result.ContinuationPoint},
			})
			if err != nil {
				return nil, false, fmt.Errorf("browse next %s: %w", parent.id, err)
			}
			results = next.Results
		}
	}
	return variables, false, nil
}
