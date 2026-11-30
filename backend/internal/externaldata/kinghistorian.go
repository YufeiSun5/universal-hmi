package externaldata

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/YufeiSun5/universal-hmi/backend/internal/acquisition"
	"github.com/YufeiSun5/universal-hmi/backend/internal/authorization"
	"github.com/YufeiSun5/universal-hmi/backend/internal/kinghistorian"
	"github.com/YufeiSun5/universal-hmi/backend/internal/points"
)

const HistorianScreenID = "kinghistorian-gateway"

type Historian struct {
	Client *kinghistorian.Client
	Points *points.Service
}

type HistorianPoint struct {
	ID      string `json:"id"`
	Station string `json:"station"`
	Name    string `json:"name"`
	Unit    string `json:"unit"`
}

func (s *Service) SetHistorian(client *kinghistorian.Client, catalog *points.Service) {
	s.historian = &Historian{Client: client, Points: catalog}
}

func (s *Service) historianPoints(ctx context.Context, pointID string) ([]points.Definition, error) {
	if s.historian == nil {
		return nil, ErrMissing
	}
	if !mayRead(ctx, HistorianScreenID) {
		return nil, authorization.ErrDenied
	}
	actor, managed := authorization.FromContext(ctx)
	catalog := s.historian.Points.List()
	items := make([]points.Definition, 0)
	unbound := make([]points.Definition, 0)
	for _, p := range catalog {
		if (pointID != "" && p.ID != pointID) || (managed && !actor.Station(p.Station)) {
			continue
		}
		if p.HistorianTag != "" {
			items = append(items, p)
		} else if p.SourceType == "opcua" {
			unbound = append(unbound, p)
		}
	}
	if len(unbound) == 0 {
		return items, nil
	}
	tags, err := s.historian.Client.Tags(ctx)
	if err != nil {
		if len(items) > 0 {
			return items, nil
		}
		return nil, err
	}
	matches := matchHistorianTags(catalog, tags)
	for _, p := range unbound {
		if p.HistorianTag = matches[p.ID]; p.HistorianTag != "" {
			items = append(items, p)
		}
	}
	return items, nil
}

func historianName(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '＿' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, name)
}

func matchHistorianTags(catalog []points.Definition, tags []kinghistorian.Tag) map[string]string {
	byName := make(map[string]map[string]bool)
	for _, tag := range tags {
		for _, raw := range []string{tag.Name, tag.Description} {
			name := historianName(raw)
			if name == "" {
				continue
			}
			if byName[name] == nil {
				byName[name] = make(map[string]bool)
			}
			byName[name][tag.ID] = true
		}
	}
	claimed := make(map[string]int)
	matches := make(map[string]string)
	for _, p := range catalog {
		if p.HistorianTag != "" {
			claimed[p.HistorianTag]++
			continue
		}
		if p.SourceType != "opcua" {
			continue
		}
		candidates := make(map[string]bool)
		for _, raw := range []string{p.Name, acquisition.OPCUAStringIdentifier(p.SourcePath)} {
			for id := range byName[historianName(raw)] {
				candidates[id] = true
			}
		}
		for id := range candidates {
			claimed[id]++
			if len(candidates) == 1 {
				matches[p.ID] = id
			}
		}
	}
	for point, id := range matches {
		if claimed[id] != 1 {
			delete(matches, point)
		}
	}
	return matches
}

func (s *Service) HistorianPoints(ctx context.Context) ([]HistorianPoint, error) {
	points, err := s.historianPoints(ctx, "")
	if err != nil {
		return nil, err
	}
	items := make([]HistorianPoint, 0, len(points))
	for _, p := range points {
		items = append(items, HistorianPoint{p.ID, p.Station, p.Name, p.Unit})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Station == items[j].Station {
			return items[i].Name < items[j].Name
		}
		return items[i].Station < items[j].Station
	})
	return items, nil
}

func (s *Service) QueryHistorian(ctx context.Context, req kinghistorian.Request) (kinghistorian.Result, error) {
	if req.PointID == "" {
		return kinghistorian.Result{}, fmt.Errorf("请选择 KingHistorian 测点")
	}
	ctx, cancel := context.WithTimeout(ctx, 24*time.Second)
	defer cancel()
	items, err := s.historianPoints(ctx, req.PointID)
	if err != nil {
		return kinghistorian.Result{}, err
	}
	for _, p := range items {
		if p.ID == req.PointID {
			result, err := s.historian.Client.Read(ctx, p.HistorianTag, req)
			if err == nil {
				if a, managed := authorization.FromContext(ctx); managed && !a.Active() {
					return kinghistorian.Result{}, authorization.ErrDenied
				}
			}
			return result, err
		}
	}
	return kinghistorian.Result{}, fmt.Errorf("测点不存在、未绑定 KingHistorian 或当前账号无访问权限")
}
