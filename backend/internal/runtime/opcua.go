package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/YufeiSun5/universal-hmi/backend/internal/acquisition"
)

type OPCUAScan struct {
	Count     int  `json:"count"`
	Truncated bool `json:"truncated"`
}

// ScanOPCUA opens a temporary read-only session. Browsing does not start the
// source supervisor or apply any point definitions.
func (e *Engine) ScanOPCUA(ctx context.Context, id string) (OPCUAScan, error) {
	e.mu.Lock()
	var source acquisition.Source
	for _, candidate := range e.sources {
		if candidate.ID == id && candidate.Protocol == "opcua" {
			source = candidate
			break
		}
	}
	if source.ID == "" || e.opcuaScanning {
		e.mu.Unlock()
		return OPCUAScan{}, fmt.Errorf("OPC UA 来源不存在或已有扫描在进行")
	}
	e.opcuaScanning = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.opcuaScanning = false
		e.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	session, err := acquisition.OpenOPCUA(ctx, source)
	if err != nil {
		return OPCUAScan{}, err
	}
	defer session.Close()
	variables, truncated, err := session.BrowseVariables(ctx, 4096)
	if err != nil {
		return OPCUAScan{}, err
	}
	rows := make([]acquisition.Raw, 0, len(variables))
	for start := 0; start < len(variables); start += 100 {
		paths := make([]string, 0, 100)
		for _, variable := range variables[start:min(start+100, len(variables))] {
			paths = append(paths, variable.NodeID)
		}
		batch, err := session.Read(ctx, paths)
		if err != nil {
			return OPCUAScan{}, err
		}
		rows = append(rows, batch...)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, saved := range e.sources {
		if saved.ID != id {
			continue
		}
		if saved.Protocol != source.Protocol || saved.Endpoint != source.Endpoint {
			break
		}
		if err := ctx.Err(); err != nil {
			return OPCUAScan{}, err
		}
		e.clearDiscoveryLocked(id)
		e.observeDiscoveryLocked(id, rows)
		scan := OPCUAScan{Truncated: truncated}
		for _, node := range variables {
			key := inputKey{id, "", node.NodeID}
			item, ok := e.discovered[key]
			if !ok {
				scan.Truncated = true
				continue
			}
			if name := strings.TrimSpace(node.Name); name != "" {
				item.Name = discoveryText(name, 256)
			}
			item.BrowsePath = discoveryText(node.BrowsePath, 1024)
			e.discovered[key] = item
			scan.Count++
		}
		return scan, nil
	}
	return OPCUAScan{}, fmt.Errorf("扫描期间来源配置已改变，请重新扫描")
}

func (e *Engine) openOPCUA(s acquisition.Source, r *sourceRun) (*activeEndpoint, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	session, err := acquisition.OpenOPCUA(ctx, s)
	cancel()
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	select {
	case <-r.stop:
		err = fmt.Errorf("connection cancelled")
	case <-e.stop:
		err = fmt.Errorf("shutting down")
	default:
		e.invalidateSourceLocked(s.ID)
		e.clearSourceSamplesLocked(s.ID)
		e.sourceState[s.ID] = "connected"
	}
	generation := e.connectionGeneration[s.ID]
	e.mu.Unlock()
	if err != nil {
		session.Close()
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	lost := make(chan struct{}, 1)
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			err := e.pollOPCUA(ctx, session, s.ID, generation)
			if err != nil {
				if ctx.Err() == nil {
					lost <- struct{}{}
				}
				return
			}
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
		}
	}()
	return &activeEndpoint{
		lost: lost,
		close: func() {
			stop()
			<-done
			session.Close()
		},
	}, nil
}

func (e *Engine) pollOPCUA(ctx context.Context, session *acquisition.OPCUASession, id string, generation uint64) error {
	if !session.Connected() {
		return fmt.Errorf("OPC UA connection closed")
	}
	e.mu.Lock()
	paths := make([]string, 0)
	version := e.version
	for _, point := range e.active {
		if point.SourceType == "opcua" && point.SourceID == id {
			paths = append(paths, point.SourcePath)
		}
	}
	e.mu.Unlock()
	for start := 0; start < len(paths); start += 100 {
		request, cancel := context.WithTimeout(ctx, 4*time.Second)
		rows, err := session.Read(request, paths[start:min(start+100, len(paths))])
		cancel()
		if err != nil {
			return err
		}
		for i := range rows {
			rows[i].ConfigVersion = version
		}
		e.receiveSource(id, generation, rows)
	}
	return nil
}
