import { describe, expect, it } from 'vitest';
import type { Page, PropertySchema } from '@/types';
import { computeRollup } from './rollup';

function makeRow(id: string, title: string, properties: Record<string, unknown>): Page {
  return {
    id,
    parent_id: null,
    database_id: 'db_main',
    title,
    icon: '📄',
    cover_url: '',
    is_database: false,
    content_json: { type: 'doc', content: [] },
    plain_text: '',
    summary: '',
    tags: [],
    properties,
    position: 0,
    is_favorite: false,
    is_full_width: false,
    is_trashed: false,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-02T00:00:00Z',
  };
}

describe('computeRollup', () => {
  const targetSchema: PropertySchema[] = [
    { id: 't_title', name: '任务', type: 'title' },
    { id: 't_hours', name: '工时', type: 'number' },
    { id: 't_status', name: '状态', type: 'select' },
    { id: 't_double', name: '双倍工时', type: 'formula', formula_expression: 'prop("工时") * 2' },
  ];

  const targetRows: Page[] = [
    makeRow('t1', '设计', { t_hours: 4, t_status: '完成' }),
    makeRow('t2', '开发', { t_hours: 10, t_status: '进行中' }),
    makeRow('t3', '测试', { t_hours: '', t_status: '完成' }),
    makeRow('t4', '上线', { t_hours: 6, t_status: '' }),
  ];

  const mainSchema: PropertySchema[] = [
    { id: 'm_title', name: '项目', type: 'title' },
    { id: 'm_rel', name: '关联任务', type: 'relation', relation_database_id: 'db_tasks' },
  ];

  const relatedDatabases = {
    db_tasks: { schema: targetSchema, rows: targetRows },
  };

  const projectRow = makeRow('p1', 'Woqu v1.0', { m_rel: ['t1', 't2', 't3', 't4'] });

  it('computes count_all, count_values, count_empty, count_unique, and percentages', () => {
    const base = { id: 'r1', name: '汇总', type: 'rollup' as const, rollup_relation_id: 'm_rel', rollup_target_prop_id: 't_status' };

    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'count_all' }, mainSchema, relatedDatabases)).toEqual({
      raw: 4,
      formatted: '4',
    });
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'count_values' }, mainSchema, relatedDatabases)).toEqual({
      raw: 3,
      formatted: '3',
    });
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'count_empty' }, mainSchema, relatedDatabases)).toEqual({
      raw: 1,
      formatted: '1',
    });
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'count_unique' }, mainSchema, relatedDatabases)).toEqual({
      raw: 2,
      formatted: '2',
    });
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'percent_not_empty' }, mainSchema, relatedDatabases)).toEqual({
      raw: 75,
      formatted: '75%',
    });
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'percent_empty' }, mainSchema, relatedDatabases)).toEqual({
      raw: 25,
      formatted: '25%',
    });
  });

  it('computes numeric aggregations (sum, avg, median, min, max, range)', () => {
    const base = { id: 'r2', name: '工时汇总', type: 'rollup' as const, rollup_relation_id: 'm_rel', rollup_target_prop_id: 't_hours' };

    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'sum' }, mainSchema, relatedDatabases)).toEqual({
      raw: 20,
      formatted: '20',
    });
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'avg' }, mainSchema, relatedDatabases).formatted).toBe('6.67');
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'median' }, mainSchema, relatedDatabases)).toEqual({
      raw: 6,
      formatted: '6',
    });
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'min' }, mainSchema, relatedDatabases)).toEqual({
      raw: 4,
      formatted: '4',
    });
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'max' }, mainSchema, relatedDatabases)).toEqual({
      raw: 10,
      formatted: '10',
    });
    expect(computeRollup(projectRow, { ...base, rollup_aggregation: 'range' }, mainSchema, relatedDatabases)).toEqual({
      raw: 6,
      formatted: '6',
    });
  });

  it('supports rolling up formula columns and show_unique / show_original', () => {
    const formulaRollup: PropertySchema = {
      id: 'r3',
      name: '双倍工时合计',
      type: 'rollup',
      rollup_relation_id: 'm_rel',
      rollup_target_prop_id: 't_double',
      rollup_aggregation: 'sum',
    };
    expect(computeRollup(projectRow, formulaRollup, mainSchema, relatedDatabases)).toEqual({
      raw: 40,
      formatted: '40',
    });

    const uniqueStatus: PropertySchema = {
      id: 'r4',
      name: '去重状态',
      type: 'rollup',
      rollup_relation_id: 'm_rel',
      rollup_target_prop_id: 't_status',
      rollup_aggregation: 'show_unique',
    };
    expect(computeRollup(projectRow, uniqueStatus, mainSchema, relatedDatabases)).toEqual({
      raw: ['完成', '进行中'],
      formatted: '完成, 进行中',
    });
  });

  it('detects cyclic self-referential rollups cleanly without stack overflow', () => {
    const cyclicSchema: PropertySchema[] = [
      { id: 'c_title', name: '节点', type: 'title' },
      { id: 'c_rel', name: '子项', type: 'relation', relation_database_id: 'db_cycle' },
      {
        id: 'c_roll',
        name: '递归汇总',
        type: 'rollup',
        rollup_relation_id: 'c_rel',
        rollup_target_prop_id: 'c_roll',
        rollup_aggregation: 'sum',
      },
    ];
    const rowA = makeRow('a', 'A', { c_rel: ['b'] });
    const rowB = makeRow('b', 'B', { c_rel: ['a'] });
    const dbs = { db_cycle: { schema: cyclicSchema, rows: [rowA, rowB] } };

    const res = computeRollup(rowA, cyclicSchema[2], cyclicSchema, dbs);
    expect(res).toEqual({ raw: '#CYCLE!', formatted: '#CYCLE!' });
  });

  it('returns fallback dash when relation or target DB is missing', () => {
    const broken: PropertySchema = {
      id: 'r_bad',
      name: '缺失',
      type: 'rollup',
      rollup_relation_id: 'nonexistent',
      rollup_aggregation: 'sum',
    };
    expect(computeRollup(projectRow, broken, mainSchema, relatedDatabases)).toEqual({
      raw: null,
      formatted: '—',
    });
  });
});
