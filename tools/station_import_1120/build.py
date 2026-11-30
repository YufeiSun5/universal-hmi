"""Build the Taoyuan station import from the supplied offline exports."""

import argparse
import collections
import csv
import hashlib
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(ROOT / 'tools' / folder) for folder in ('picx_restore_1103', 'picx_update_1104')]
from arrows import apply
from inspect_inputs import csvread, xmlread
from layout import make, p
from spacing import place

SITE = '壹品桃源三期'
PREFIX = '壹品桃源'
ZONES = {'高区': '03-004-01', '低区': '03-004-02'}
IDENTITY = 'zhuanghe-taoyuan-20261120'
TOPIC = 'datachange_S_KIO_Project'
DEFAULT_SOURCE = 'source-1793013239860'
COLUMNS = {
    1: 'zh-m11', 2: 'zh-m12', 3: 'zh-m13', 4: 'zh-m14', 5: 'zh-m16',
    7: 'zh-m5', 8: 'zh-m6', 9: 'zh-m7', 10: 'zh-m8', 13: 'zh-m1',
    14: 'zh-m3', 18: 'zh-m20', 21: 'zh-m23', 22: 'zh-m24',
    23: 'zh-m25', 24: 'zh-m26', 25: 'zh-m27', 26: 'zh-m28',
    33: 'zh-local-valve', 34: 'zh-makeup2-current', 35: 'zh-makeup2-frequency',
}


def read(path):
    return json.loads(path.read_text('utf-8-sig'))


def write(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')


def digest(text):
    return hashlib.sha256(text.encode()).hexdigest()[:24]


def history_rows(path):
    sql = path.read_text('utf-8-sig').replace("''", "'")
    for zone, code in ZONES.items():
        assert f"'{code}', N'{SITE}{zone}'" in sql
    field_pattern = re.compile(
        r"\('Value(\d{2})',\s*'([^']+)',\s*N'[^']+',\s*(?:N'([^']*)'|NULL),"
        r"\s*(?:N'([^']+)'|NULL),\s*(?:N'([^']+)'|NULL),\s*([01])\)"
    )
    rows = {}
    for number, code, unit, common, suffix, delta in field_pattern.findall(sql):
        if not common and not suffix:
            continue
        assert delta == '0'
        rows[int(number)] = (code, unit, {zone: common or PREFIX + zone + suffix for zone in ZONES})
    assert set(rows) == COLUMNS.keys() | {40}
    assert rows[40] == ('ER_SumpLevel', '', dict.fromkeys(ZONES, PREFIX + '积水坑液位'))
    return rows


def process_screens(pictures, variables):
    for zone in ZONES:
        bindings, audit = [], []
        station = SITE + zone
        path = pictures / f'{station}.picx'
        raw = path.read_bytes()
        key, document, _, readings = make(station, station, raw)
        screen_id = 'sc_imp_' + digest(json.dumps([IDENTITY, key, station], ensure_ascii=False, separators=(',', ':')))

        def bind(obj, node, name):
            point = variables[name]['definition']
            assert point['station'] in (SITE, station), (station, name)
            bindings.append({'screen_key': key, 'node_id': node['id'], 'property': 'point_id',
                             'operation': 'set', 'variable_key': variables[name]['key']})
            audit.append([station, obj['object'], node['id'], name])

        def reference(obj):
            names = {s['text'][7:] for s in obj['strings'] if s['text'].startswith('\\\\main\\') and s['text'][7:] in variables}
            assert len(names) == 1, (station, obj['object'], names)
            return names.pop()

        assert len(readings) == 23
        for obj, node in readings:
            name = reference(obj)
            node['label'] = name.removeprefix(PREFIX).removeprefix(zone)
            if node['unit_override'] == 'Mpa':
                node['unit_override'] = 'MPa'
                node['decimals'] = 2
            bind(obj, node, name)
        apply(document)
        place(document)

        objects = p.objects_from(p.strings_from(raw))
        by_node = {f'ks-{obj["object"]}-{i}': obj for i, obj in enumerate(objects)}
        pumps = [node for node in document['nodes']
                 if node['kind'] == 'text' and re.fullmatch(r'[12]#(?:循环|补水)泵', node['text'])]
        assert len(pumps) == 4
        document['nodes'] = [node for node in document['nodes']
                             if node.get('label') != '状态灯（无实时状态）']
        for label in pumps:
            obj = by_node[label['id']]
            frequency = reference(obj)
            number, family = label['text'].split('#')
            expected = PREFIX + zone + number + '号' + family.replace('循环', '混水')
            assert frequency == expected + '频率反馈'
            feedback = expected + '运行状态'
            assert variables[feedback]['definition']['data_type'] == 'BOOL'
            lamp = p.text_node('state-' + label['id'], '', label['x'] - 20,
                               label['y'] + (label['height'] - 16) / 2, 16, 16)
            lamp.update(kind='ellipse', label=label['text'] + ' · 运行反馈', color='#64748b', fill='#94a3b8',
                        state_display={'active_value': 1, 'inactive_value': 0, 'active_text': '运行',
                                       'inactive_text': '停止', 'active_color': '#16a34a', 'inactive_color': '#dc2626'})
            bind(obj, lamp, feedback)
            document['nodes'].append(lamp)
        yield zone, screen_id, {'key': key, 'document': document}, bindings, audit


def overview_update(overview, history, source):
    assert overview['format'] == 'universal-hmi-live-overview' and overview['version'] == 1
    assert set(COLUMNS.values()) <= {column['id'] for column in overview['columns']}
    rows = [row for row in overview['rows'] if row['station'] not in {SITE + zone for zone in ZONES}]
    anchor, = [i for i, row in enumerate(rows) if row['site'] == '西所' and row['station'] == '红光美苑首站']
    assert all(row.get('site') != '西所' for row in rows[anchor + 1:])
    for i, (zone, code) in enumerate(ZONES.items(), start=1):
        bindings = {column: {'source_id': source, 'source_path': history[number][2][zone]}
                    for number, column in COLUMNS.items()}
        rows.insert(anchor + i, {'id': 'zh-' + code, 'name': SITE, 'site': '西所', 'area': zone,
                                'station': SITE + zone, 'bindings': bindings})
    return {**overview, 'rows': rows}


def navigation_update(nav, screen_ids):
    assert nav['format'] == 'universal-hmi-page-navigation' and nav['version'] == 1
    nodes = nav['nodes'].copy()
    prior = next((node for node in nodes if node['label'] == SITE), None)
    if prior:
        assert not prior.get('screen_id') and all(child['label'] in ZONES for child in prior.get('children', []))
        nodes.remove(prior)
    anchor, = [i for i, node in enumerate(nodes) if node['label'] == '红光美苑换热站']
    children = [{'id': 'nav-taoyuan-' + ZONES[zone], 'label': zone,
                 'screen_id': screen_ids[zone], 'icon': 'circle'} for zone in ZONES]
    nodes.insert(anchor + 1, {'id': prior['id'] if prior else 'nav-yipintaoyuan-phase3',
                              'label': SITE, 'icon': 'station', 'children': children})
    return {**nav, 'nodes': nodes}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--input', type=Path, required=True, help='Extracted 1120, 1120ks and db directories')
    parser.add_argument('--overview', type=Path, required=True, help='Current live overview export')
    parser.add_argument('--navigation', type=Path, required=True, help='Current page navigation export')
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--source', default=DEFAULT_SOURCE, help='KingIO source ID in the destination')
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    kio = csvread(args.input / '1120/kio.csv')
    ks = xmlread(args.input / '1120/ks.xml')
    sql, = (args.input / 'db/01_新增站区定义').glob('*.sql')
    history = history_rows(sql)
    units = {name: unit for _, unit, tags in history.values() for name in tags.values()}
    variables, variable_targets, point_audit = {}, {}, []
    dtype = {'IOFloat': 'FLOAT', 'IOShort': 'INT', 'IODisc': 'BOOL'}
    for name, tag in sorted(kio.items()):
        if tag['TagGroup'] != SITE:
            continue
        assert name.startswith(PREFIX) and ks[name]['IOAccess'] == f'server01.{name}.Value'
        assert ks[name]['IOEnable'] == '1' and tag['Enable'] == '是' and tag['MqttForwardMode'] == '每次采集记录'
        zone = next((zone for zone in ZONES if name.startswith(PREFIX + zone)), '')
        station = SITE + zone
        unit = units.get(name, 'MPa' if name.endswith('除污器后压力') else '')
        point_id = 'pt_' + digest(IDENTITY + '/' + name)
        key = 'var_' + point_id
        variables[name] = {'key': key, 'definition': {
            'name': name, 'station': station, 'data_type': dtype[tag['TagDataType']],
            'source_type': 'mqtt', 'source_id': args.source, 'source_path': name, 'topic': TOPIC,
            'unit': unit, 'scale_factor': 1, 'offset': 0, 'writable': False, 'rw_mode': 'R', 'stale_ms': 5000,
        }}
        variable_targets[key] = {'mode': 'create', 'id': point_id}
        point_audit.append([station, name, tag['ItemName'], tag['ItemDataType'], tag['ItemAccessMode'], point_id])
    assert collections.Counter(v['definition']['station'] for v in variables.values()) == {
        SITE: 10, SITE + '高区': 35, SITE + '低区': 35,
    }
    assert set(units) <= variables.keys()

    converted = list(process_screens(args.input / '1120ks', variables))
    screen_ids = {zone: screen_id for zone, screen_id, *_ in converted}
    screens = [screen for _, _, screen, _, _ in converted]
    bindings = [binding for _, _, _, items, _ in converted for binding in items]
    stations = {name: name for name in (SITE, *(SITE + zone for zone in ZONES))}
    bundle = {'format': 'universal-hmi-process-bundle', 'version': 1,
              'screens': screens, 'variables': list(variables.values()), 'bindings': bindings}
    request = {'import_identity': IDENTITY, 'bundle': bundle, 'variable_targets': variable_targets,
               'screen_targets': {s['key']: {'mode': 'create'} for s in screens},
               'station_map': stations, 'create_stations': list(stations), 'source_map': {args.source: args.source}}
    write(args.output / '01-工艺画面与变量.json', {'retry_request': request})
    write(args.output / '02-数据总览配置.json', overview_update(read(args.overview), history, args.source))
    write(args.output / '03-工艺图菜单.json', navigation_update(read(args.navigation), screen_ids))
    write(args.output / '历史字段对应.json', {'zones': ZONES, 'fields': [
        {'sample_column': f'Value{n:02}', 'point_code': code, 'unit': unit, 'source_paths': tags}
        for n, (code, unit, tags) in sorted(history.items())
    ]})
    for filename, columns, rows in (
        ('变量核对.csv', ['归属', 'KIO路径', 'PLC地址', 'PLC类型', 'KIO访问', '导入ID'], point_audit),
        ('画面绑定核对.csv', ['站区', '原图对象', '画面节点', 'KIO路径'],
         [row for _, _, _, _, rows in converted for row in rows]),
    ):
        with (args.output / filename).open('w', encoding='utf-8-sig', newline='') as file:
            writer = csv.writer(file)
            writer.writerow(columns)
            writer.writerows(rows)


if __name__ == '__main__':
    main()
