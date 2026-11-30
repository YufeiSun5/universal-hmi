import 'package:flutter/material.dart';

import '../../shared/api.dart';
import '../../shared/date_time_field.dart';
import '../trend.dart';

const _modes = {'history': '历史明细', 'step': '步进采样', 'stats': '分时统计'};
const _statistics = {
  'max': '最大值',
  'min': '最小值',
  'avg': '平均值',
  'count': '条数',
  'sum': '求和',
  'range': '极差',
};

class KingHistorianWorkspace extends StatefulWidget {
  const KingHistorianWorkspace({
    super.key,
    required this.api,
    required this.screenID,
  });

  final PlatformApi api;
  final String screenID;

  @override
  State<KingHistorianWorkspace> createState() => _KingHistorianWorkspaceState();
}

class _KingHistorianWorkspaceState extends State<KingHistorianWorkspace> {
  late final to = TextEditingController(
    text: beijingText(beijingNow(), time: true),
  );
  late final from = TextEditingController(
    text: beijingText(
      beijingNow().subtract(const Duration(hours: 1)),
      time: true,
    ),
  );
  final interval = TextEditingController(text: '60');
  final minimum = TextEditingController();
  final maximum = TextEditingController();
  List<Json> points = [];
  String mode = 'history', quality = 'all', pointID = '';
  bool loading = true, busy = false;
  String? error;
  Json? result;
  Json? appliedQuery;
  List<String?> cursors = [null];
  int page = 0;

  String get path => '/api/v1/external/screens/${widget.screenID}';

  @override
  void initState() {
    super.initState();
    loadPoints();
  }

  @override
  void dispose() {
    for (final controller in [from, to, interval, minimum, maximum]) {
      controller.dispose();
    }
    super.dispose();
  }

  Future<void> loadPoints() async {
    setState(() {
      loading = true;
      error = null;
    });
    try {
      final response = await widget.api.request('GET', '$path/stations');
      if (!mounted) return;
      final items = objects(response['items']);
      setState(() {
        points = items;
        if (!items.any((item) => item['id'] == pointID)) {
          pointID = items.isEmpty ? '' : items.first['id'] as String;
          result = null;
        }
      });
    } catch (e) {
      if (mounted) setState(() => error = '$e');
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  Future<void> query() async {
    final start = DateTime.tryParse(beijingIso(from.text));
    final end = DateTime.tryParse(beijingIso(to.text));
    final step = int.tryParse(interval.text);
    final low = double.tryParse(minimum.text);
    final high = double.tryParse(maximum.text);
    if (start == null || end == null || !end.isAfter(start)) {
      setState(() => error = '请选择有效的起止时间');
      return;
    }
    if (mode != 'history' && (step == null || step <= 0)) {
      setState(() => error = '请输入有效的间隔秒数');
      return;
    }
    if (mode == 'history' &&
        (minimum.text.isNotEmpty && (low == null || !low.isFinite) ||
            maximum.text.isNotEmpty && (high == null || !high.isFinite))) {
      setState(() => error = '请输入有效的数值范围');
      return;
    }
    await loadPage(
      {
        'point_id': pointID,
        'mode': mode,
        'from': start.toUtc().toIso8601String(),
        'to': end.toUtc().toIso8601String(),
        if (mode != 'history') 'interval_seconds': step,
        if (mode == 'history') ...{
          'quality': quality,
          'minimum': low,
          'maximum': high,
        },
      },
      0,
      [null],
    );
  }

  Future<void> loadPage(Json criteria, int index, List<String?> anchors) async {
    final anchor = anchors[index];
    setState(() {
      busy = true;
      error = null;
      if (!identical(criteria, appliedQuery)) result = null;
    });
    try {
      final response = await widget.api.request(
        'POST',
        '$path/query',
        body: {...criteria, 'page_from': ?anchor},
      );
      if (!mounted) return;
      setState(() {
        appliedQuery = criteria;
        page = index;
        cursors = [
          ...anchors.take(index + 1),
          if (response['next_from'] case final String next) next,
        ];
        result = response;
      });
    } catch (e) {
      if (mounted) setState(() => error = '$e');
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Widget dropdown(
    String label,
    String value,
    Map<String, String> choices,
    ValueChanged<String> change,
  ) => DropdownButtonFormField<String>(
    key: ValueKey((label, value)),
    initialValue: choices.containsKey(value) ? value : null,
    isExpanded: true,
    decoration: InputDecoration(labelText: label),
    items: [
      for (final item in choices.entries)
        DropdownMenuItem(
          value: item.key,
          child: Text(item.value, overflow: TextOverflow.ellipsis),
        ),
    ],
    onChanged: loading || busy
        ? null
        : (value) {
            if (value != null) change(value);
          },
  );

  Widget textInput(TextEditingController controller, String label) => TextField(
    controller: controller,
    enabled: !busy,
    keyboardType: const TextInputType.numberWithOptions(
      decimal: true,
      signed: true,
    ),
    decoration: InputDecoration(labelText: label),
  );

  @override
  Widget build(BuildContext context) {
    final series = objects(result?['series']);
    final rows = [
      for (final group in series)
        for (final row in objects(group['rows']))
          (group: group['name'] as String, row: row),
    ];
    final chart = [
      if (mode == 'step')
        for (final entry in rows)
          if (entry.row['quality'] == 3 || entry.row['quality'] == 192)
            {
              'point_id': pointID,
              'source_time': entry.row['time'],
              'value': num.tryParse('${entry.row['value']}'),
            },
    ];
    final c = Theme.of(context).colorScheme;
    return Padding(
      padding: const EdgeInsets.all(12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Wrap(
            spacing: 12,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              SizedBox(
                width: 235,
                child: dropdown(
                  '测点',
                  pointID,
                  {
                    for (final point in points)
                      point['id'] as String:
                          '${point['station']} / ${point['name']}',
                  },
                  (value) => setState(() {
                    pointID = value;
                    result = null;
                  }),
                ),
              ),
              SizedBox(
                width: 130,
                child: dropdown(
                  '查询方式',
                  mode,
                  _modes,
                  (value) => setState(() {
                    mode = value;
                    result = null;
                  }),
                ),
              ),
              SizedBox(
                width: 196,
                child: DateTimeField(
                  controller: from,
                  label: '开始（北京时间）',
                  includeTime: true,
                  enabled: !busy,
                ),
              ),
              SizedBox(
                width: 196,
                child: DateTimeField(
                  controller: to,
                  label: '结束（北京时间）',
                  includeTime: true,
                  enabled: !busy,
                ),
              ),
              if (mode == 'history') ...[
                SizedBox(
                  width: 110,
                  child: dropdown('质量', quality, const {
                    'all': '全部',
                    'good': '好质量',
                    'other': '其他',
                  }, (value) => setState(() => quality = value)),
                ),
                SizedBox(width: 100, child: textInput(minimum, '数值下限')),
                SizedBox(width: 100, child: textInput(maximum, '数值上限')),
              ] else
                SizedBox(width: 130, child: textInput(interval, '间隔（秒）')),
              FilledButton(
                onPressed: loading || busy || pointID.isEmpty ? null : query,
                child: const Text('查询'),
              ),
              IconButton(
                tooltip: '刷新测点',
                onPressed: loading || busy ? null : loadPoints,
                icon: const Icon(Icons.refresh),
              ),
            ],
          ),
          const SizedBox(height: 12),
          if (loading || busy) const LinearProgressIndicator(),
          if (error != null) Text(error!, style: TextStyle(color: c.error)),
          if (!loading && error == null && points.isEmpty)
            const Text('暂无可查询的测点。系统会自动关联名称唯一的 OPC UA 点位，重名或未匹配的点位可手动指定。'),
          if (result != null) ...[
            Wrap(
              spacing: 8,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                OutlinedButton(
                  onPressed: busy || loading || page == 0
                      ? null
                      : () => loadPage(appliedQuery!, page - 1, cursors),
                  child: const Text('上一页'),
                ),
                Text('第 ${page + 1} 页 · ${rows.length} 条'),
                OutlinedButton(
                  onPressed: busy || loading || page + 1 >= cursors.length
                      ? null
                      : () => loadPage(appliedQuery!, page + 1, cursors),
                  child: const Text('下一页'),
                ),
              ],
            ),
            if (rows.isEmpty) const Text('本页时段没有历史数据'),
          ],
          if (chart.any((row) => row['value'] != null))
            SizedBox(
              height: 200,
              child: Trend(
                rows: chart,
                names: {
                  for (final p in points)
                    p['id'] as String: p['name'] as String,
                },
              ),
            ),
          if (rows.isNotEmpty) ...[
            _tableRow([
              '时间（北京时间）',
              mode == 'stats' ? '统计项' : '质量',
              '原始值',
            ], header: true),
            Expanded(
              child: ListView.builder(
                key: ValueKey((appliedQuery, page)),
                itemCount: rows.length,
                itemBuilder: (context, index) {
                  final (group: group, row: row) = rows[index];
                  final code = row['quality'];
                  final time = DateTime.parse(
                    row['time'] as String,
                  ).toUtc().add(const Duration(hours: 8));
                  return _tableRow([
                    beijingStamp(time).replaceFirst('T', ' '),
                    if (mode == 'stats')
                      _statistics[group] ?? group
                    else if (code == null)
                      '—'
                    else if (code == 3 || code == 192)
                      '好（$code）'
                    else
                      '其他（$code）',
                    '${row['value'] ?? '—'}',
                  ]);
                },
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _tableRow(List<String> columns, {bool header = false}) => Container(
    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 7),
    decoration: BoxDecoration(
      border: Border(bottom: BorderSide(color: Theme.of(context).dividerColor)),
    ),
    child: Row(
      children: [
        for (var i = 0; i < columns.length; i++)
          Expanded(
            flex: i == 0 ? 2 : 1,
            child: Text(
              columns[i],
              style: header
                  ? const TextStyle(fontWeight: FontWeight.w600)
                  : null,
            ),
          ),
      ],
    ),
  );
}
