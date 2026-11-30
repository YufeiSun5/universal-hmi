package externaldata

import (
	"context"
	"fmt"
	"sort"
	"time"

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

func (s *Service) historianPoints(ctx context.Context) ([]points.Definition, error) {
	if s.historian == nil {
		return nil, ErrMissing
	}
	if !mayRead(ctx, HistorianScreenID) {
		return nil, authorization.ErrDenied
	}
	actor, managed := authorization.FromContext(ctx)
	items := make([]points.Definition, 0)
	for _, p := range s.historian.Points.List() {
		if p.HistorianTag != "" && (!managed || actor.Station(p.Station)) {
			items = append(items, p)
		}
	}
	return items, nil
}

func (s *Service) HistorianPoints(ctx context.Context) ([]HistorianPoint, error) {
	points, err := s.historianPoints(ctx)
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
	items, err := s.historianPoints(ctx)
	if err != nil {
		return kinghistorian.Result{}, err
	}
	for _, p := range items {
		if p.ID == req.PointID {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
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
