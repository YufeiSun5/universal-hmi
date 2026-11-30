package runtime

import (
	"context"
	"fmt"
	"time"

	"github.com/YufeiSun5/universal-hmi/backend/internal/acquisition"
)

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
