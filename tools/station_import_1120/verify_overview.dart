// Stage inside app/test to exercise the production overview and menu imports.
import 'dart:convert';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:universal_hmi/features/live_overview/transfer.dart';
import 'package:universal_hmi/features/live_overview/visibility.dart';
import 'package:universal_hmi/features/live_overview/workspace.dart';
import 'package:universal_hmi/features/process/page_navigation.dart';
import 'package:universal_hmi/shared/api.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  testWidgets('Taoyuan import resolves both zones and preserves old rows', (
    tester,
  ) async {
    final out = Platform.environment['STATION_1120_DELIVERY']!;
    final scratch = Platform.environment['STATION_1120_SCRATCH']!;
    final oldOverview = Platform.environment['STATION_1120_OLD_OVERVIEW']!;
    final oldMenu = Platform.environment['STATION_1120_OLD_MENU']!;
    final points =
        (jsonDecode(File('$scratch/verified-points.json').readAsStringSync())
                as Json)
            .cast<String, Json>();
    final old = OverviewImport.decode(
      File(oldOverview).readAsBytesSync(),
      points,
    );
    final next = OverviewImport.decode(
      File('$out/02-数据总览配置.json').readAsBytesSync(),
      points,
    );
    expect(old.missing, isEmpty);
    expect(next.missing, isEmpty);
    expect(next.rows, hasLength(33));
    expect(next.columns, old.columns);
    expect(next.outdoor, old.outdoor);
    expect(next.control, old.control);
    const site = '壹品桃源三期';
    final added = next.rows.where((row) => row['name'] == site).toList();
    expect(next.rows.where((row) => row['name'] != site), old.rows);
    final anchor = next.rows.indexWhere((row) => row['station'] == '红光美苑首站');
    expect(next.rows.sublist(anchor + 1, anchor + 3), added);
    expect(added.map((row) => row['site']), ['西所', '西所']);
    expect(added.map((row) => row['area']), ['高区', '低区']);
    final high = added.first['bindings'] as Map;
    final low = added.last['bindings'] as Map;
    expect(high, hasLength(21));
    expect(low, hasLength(21));
    expect({...high.values, ...low.values}, hasLength(34));
    expect(high['zh-m5'], low['zh-m5']);
    expect(high['zh-m20'], low['zh-m20']);
    expect(high['zh-m11'], isNot(low['zh-m11']));
    expect(high['zh-m2'], isNull);
    expect(low['zh-m31'], isNull);

    final menu = decodeNavigationFile(
      File('$out/03-工艺图菜单.json').readAsBytesSync(),
    );
    final priorMenu = decodeNavigationFile(File(oldMenu).readAsBytesSync());
    final nodes = (menu['nodes'] as List).cast<Json>();
    final parentIndex = nodes.indexWhere((node) => node['label'] == '红光美苑换热站');
    final node = nodes[parentIndex + 1];
    expect(node['label'], site);
    expect(navigationChildren(node).map((n) => n['label']), ['高区', '低区']);
    expect(
      nodes.where((node) => node['label'] != site),
      (priorMenu['nodes'] as List).where((node) => node['label'] != site),
    );

    File('$scratch/resolved-overview.json').writeAsStringSync(
      jsonEncode({
        'columns': next.columns,
        'rows': next.rows,
        'outdoor': next.outdoor,
        'control': next.control,
      }),
    );

    final font = FontLoader('HmiCJK')
      ..addFont(rootBundle.load('assets/fonts/NotoSansCJKsc-Regular.otf'));
    await tester.runAsync(() => font.load());
    final imageKey = GlobalKey();
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(1748, 340);
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData(fontFamily: 'HmiCJK'),
        home: Scaffold(
          body: RepaintBoundary(
            key: imageKey,
            child: OverviewTable(
              columns: next.columns.where(overviewDesktopVisible).toList(),
              rows: next.rows.sublist(anchor - 4, anchor + 5),
              reading: (_, _) => const Text('—'),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.text(site), findsOneWidget);
    await tester.runAsync(() async {
      final boundary =
          imageKey.currentContext!.findRenderObject()! as RenderRepaintBoundary;
      final image = await boundary.toImage();
      final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
      File(
        '$scratch/previews/数据总览-西所.png',
      ).writeAsBytesSync(bytes!.buffer.asUint8List());
      image.dispose();
    });
    tester.view.resetPhysicalSize();
    tester.view.resetDevicePixelRatio();
  });
}
