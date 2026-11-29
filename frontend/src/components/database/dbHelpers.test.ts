import { describe, expect, it } from 'vitest';
import type { Page, PropertySchema } from '@/types';
import { applyFiltersAndSorts } from './dbHelpers';

const schema: PropertySchema[] = [
  { id: 'p_title', name: '名称', type: 'title' },
  { id: 'p_qty', name: '数量', type: 'number' },
  { id: 'p_date', name: '日期', type: 'date' },
  { id: 'p_done', name: '完成', type: 'checkbox' },
];

const baseRow: Omit<Page, 'id' | 'title' | 'properties'> = {
  parent_id: null,
  database_id: 'db-1',
  icon: '📄',
  cover_url: '',
  is_database: false,
  content_json: { type: 'doc', content: [] },
  plain_text: '',
  summary: '',
  tags: [],
  position: 1000,
  is_favorite: false,
  is_full_width: false,
  is_trashed: false,
  created_at: '2026-11-01T00:00:00Z',
  updated_at: '2026-11-01T00:00:00Z',
};

const rows: Page[] = [
  { ...baseRow, id: 'r1', title: 'A', properties: { p_title: 'A', p_qty: 10, p_date: '2026-11-10', p_done: true } },
  { ...baseRow, id: 'r2', title: 'B', properties: { p_title: 'B', p_qty: 2, p_date: '2026-11-05', p_done: false } },
  { ...baseRow, id: 'r3', title: 'C', properties: { p_title: 'C', p_qty: null, p_date: '', p_done: false } },
];

describe('dbHelpers applyFiltersAndSorts', () => {
  it('excludes empty cells from numeric gt/lt/gte/lte comparisons', () => {
    const lte10 = applyFiltersAndSorts(
      rows,
      schema,
      [{ id: 'f1', property_id: 'p_qty', operator: 'lte', value: '10' }],
      [],
      '',
      {},
    );
    expect(lte10.map((r) => r.id)).toEqual(['r1', 'r2']);

    const blankTarget = applyFiltersAndSorts(
      rows,
      schema,
      [{ id: 'f2', property_id: 'p_qty', operator: 'gt', value: '' }],
      [],
      '',
      {},
    );
    expect(blankTarget.map((r) => r.id)).toEqual(['r1', 'r2', 'r3']);
  });

  it('supports date comparisons with gt/lt/gte/lte', () => {
    const afterNov6 = applyFiltersAndSorts(
      rows,
      schema,
      [{ id: 'f3', property_id: 'p_date', operator: 'gt', value: '2026-11-06' }],
      [],
      '',
      {},
    );
    expect(afterNov6.map((r) => r.id)).toEqual(['r1']);
  });

  it('sorts numerically and always places empty values last', () => {
    const asc = applyFiltersAndSorts(rows, schema, [], [{ property_id: 'p_qty', direction: 'asc' }], '', {});
    expect(asc.map((r) => r.id)).toEqual(['r2', 'r1', 'r3']);

    const desc = applyFiltersAndSorts(rows, schema, [], [{ property_id: 'p_qty', direction: 'desc' }], '', {});
    expect(desc.map((r) => r.id)).toEqual(['r1', 'r2', 'r3']);
  });
});
