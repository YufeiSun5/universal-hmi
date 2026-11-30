// Stage under backend/.local before running. All writes use an isolated project.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"github.com/YufeiSun5/universal-hmi/backend/internal/navigation"
	"github.com/YufeiSun5/universal-hmi/backend/internal/overview"
	"github.com/YufeiSun5/universal-hmi/backend/internal/points"
	"github.com/YufeiSun5/universal-hmi/backend/internal/process"
	"github.com/YufeiSun5/universal-hmi/backend/internal/stations"
	"github.com/YufeiSun5/universal-hmi/backend/internal/storage"
	"github.com/YufeiSun5/universal-hmi/backend/internal/transfer"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func check(ok bool, label string) {
	if !ok {
		panic(label)
	}
}

func read(path string, v any) {
	data, err := os.ReadFile(path)
	must(err)
	must(json.Unmarshal(data, v))
}

func request(path string) transfer.Request {
	var file struct {
		Request transfer.Request `json:"retry_request"`
	}
	read(path, &file)
	return file.Request
}

func importRequest(svc *transfer.Service, r transfer.Request) {
	ctx := context.Background()
	preview, err := svc.Preview(ctx, r)
	must(err)
	if len(preview.Remaining) != 0 {
		panic(fmt.Sprintf("%d unresolved: %s %s %s", len(preview.Remaining), preview.Remaining[0].Kind, preview.Remaining[0].Key, preview.Remaining[0].Message))
	}
	r.PreviewToken = preview.PreviewToken
	finished, err := svc.Commit(ctx, r)
	must(err)
	check(len(finished.Remaining) == 0, "import incomplete")
}

func documents(svc *process.Service) map[string]process.Document {
	summary, err := svc.ListAll()
	must(err)
	result := make(map[string]process.Document, len(summary))
	for _, item := range summary {
		doc, err := svc.Get(item.ID)
		must(err)
		result[doc.ID] = doc
	}
	return result
}

func main() {
	baseline, definitions, delivery, scratch := os.Args[1], os.Args[2], os.Args[3], os.Args[4]
	var beforePoints map[string]points.Definition
	read(definitions, &beforePoints)
	var initial []points.Definition
	for _, point := range beforePoints {
		initial = append(initial, point)
	}
	tmp, err := os.MkdirTemp("", "hmi-station-1120-")
	must(err)
	defer os.RemoveAll(tmp)
	data, err := json.Marshal(initial)
	must(err)
	pointFile := filepath.Join(tmp, "points.json")
	must(os.WriteFile(pointFile, data, 0600))
	ps, err := points.Open(pointFile)
	must(err)
	ss, err := process.Open(filepath.Join(tmp, "screens"))
	must(err)
	db, err := storage.Open(filepath.Join(tmp, "db"))
	must(err)
	defer db.Close()
	stationService := stations.New(db, nil)
	svc := transfer.New(ps, ss)
	svc.Stations = stationService
	svc.Sources = func() []map[string]string { return []map[string]string{{"id": "source-1793013239860"}} }
	prior := request(baseline)
	prior.CreateStations = nil
	for _, station := range prior.StationMap {
		prior.CreateStations = append(prior.CreateStations, station)
	}
	for key, target := range prior.ScreenTargets {
		target.Mode = "create"
		prior.ScreenTargets[key] = target
	}
	importRequest(svc, prior)
	beforeScreens := documents(ss)
	check(len(beforeScreens) == 31, "expected 31 baseline screens")
	added := request(filepath.Join(delivery, "01-工艺画面与变量.json"))
	importRequest(svc, added)
	afterScreens := documents(ss)
	check(len(afterScreens) == 33, "expected two additional screens")
	directory, err := stationService.List()
	must(err)
	known := map[string]bool{}
	for _, station := range directory {
		known[station.Name] = true
	}
	for _, station := range added.CreateStations {
		check(known[station], "new station missing from directory")
	}
	for id, doc := range beforeScreens {
		check(reflect.DeepEqual(doc, afterScreens[id]), "existing screen was modified")
	}
	allPoints := ps.List()
	check(len(allPoints) == len(beforePoints)+80, "expected exactly 80 new variables")
	pointMap := make(map[string]points.Definition, len(allPoints))
	pointIDs := make(map[string]bool, len(allPoints))
	for _, point := range allPoints {
		if prior, ok := beforePoints[point.ID]; ok {
			check(reflect.DeepEqual(prior, point), "existing point changed")
		} else {
			check(!point.Writable && point.RWMode == "R", "new point is writable")
		}
		pointMap[point.ID], pointIDs[point.ID] = point, true
	}
	var menu navigation.Config
	read(filepath.Join(delivery, "03-工艺图菜单.json"), &menu)
	navService := navigation.New(db, func(id string) error { _, err := ss.Get(id); return err })
	_, err = navService.Save(menu)
	must(err)
	for _, node := range menu.Nodes {
		if node.Label != "壹品桃源三期" {
			continue
		}
		for _, child := range node.Children {
			doc := afterScreens[child.ScreenID]
			check(doc.Station == node.Label+child.Label, "menu target does not match zone")
			values, lamps := 0, 0
			for _, item := range doc.Nodes {
				if item.Kind == "value" {
					p, ok := pointMap[item.PointID]
					check(ok && (p.Station == doc.Station || p.Station == node.Label), "bad process binding")
					values++
				}
				if item.StateDisplay != nil {
					p, ok := pointMap[item.PointID]
					check(ok && p.Station == doc.Station && p.DataType == "BOOL", "bad lamp binding")
					lamps++
				}
			}
			check(values == 23 && lamps == 4, "expected 23 bound values and 4 lamps per screen")
		}
	}
	importRequest(svc, added)
	check(reflect.DeepEqual(afterScreens, documents(ss)) && reflect.DeepEqual(allPoints, ps.List()), "repeat import changed records")
	data, err = json.Marshal(pointMap)
	must(err)
	must(os.WriteFile(filepath.Join(scratch, "verified-points.json"), data, 0600))
	if len(os.Args) > 5 {
		var config overview.Config
		read(os.Args[5], &config)
		_, err = overview.New(db).Save(context.Background(), config, pointIDs, stationService.CheckWritable)
		must(err)
	}
	fmt.Printf("Verified 31 -> 33 screens, %d -> %d points, 46 readings and 8 lamps, menu save and repeat import\n", len(beforePoints), len(allPoints))
}
