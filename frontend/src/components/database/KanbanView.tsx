import React, { useState } from 'react';
import {
  DndContext,
  DragOverlay,
  PointerSensor,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
} from '@dnd-kit/core';
import { Plus } from 'lucide-react';
import { useI18n } from '@/lib/i18n';
import type { DatabaseFull, Page, PropertySchema } from '@/types';
import { formatCellString, getOptionColorClass } from './dbHelpers';

interface KanbanViewProps {
  schema: PropertySchema[];
  rows: Page[];
  groupByPropId?: string;
  relatedDatabases: Record<string, DatabaseFull>;
  readonly?: boolean;
  onOpenRow: (row: Page) => void;
  onMoveRowGroup: (rowId: string, propId: string, newValue: unknown) => void;
  onCreateRowWithGroup: (propId: string, groupValue: unknown) => void;
}

const UNGROUPED = '__ungrouped__';

export const KanbanView: React.FC<KanbanViewProps> = ({
  schema,
  rows,
  groupByPropId,
  relatedDatabases,
  readonly,
  onOpenRow,
  onMoveRowGroup,
  onCreateRowWithGroup,
}) => {
  const { t } = useI18n();
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 5 } }));
  const [activeRowId, setActiveRowId] = useState<string | null>(null);

  const groupProp =
    schema.find((p) => p.id === groupByPropId) ||
    schema.find((p) => p.type === 'select' || p.type === 'checkbox');

  if (!groupProp) {
    return (
      <div className="rounded-xl border border-dashed border-slate-200 dark:border-zinc-700 p-8 text-center text-xs text-slate-400">
        {t('kanban.noGroupProp')}
      </div>
    );
  }

  const columns: Array<{ key: string; label: string; color?: string; rawVal: unknown }> =
    groupProp.type === 'checkbox'
      ? [
          { key: 'false', label: t('kanban.incomplete'), color: 'gray', rawVal: false },
          { key: 'true', label: t('kanban.completed'), color: 'green', rawVal: true },
        ]
      : [
          ...(groupProp.options || []).map((o) => ({
            key: o.name,
            label: o.name,
            color: o.color,
            rawVal: o.name,
          })),
          { key: UNGROUPED, label: t('kanban.ungrouped'), color: 'gray', rawVal: '' },
        ];

  const getRowGroupKey = (r: Page) => {
    const val = r.properties[groupProp.id];
    if (groupProp.type === 'checkbox') return val ? 'true' : 'false';
    const str = val ? String(val) : '';
    return str && columns.some((c) => c.key === str) ? str : UNGROUPED;
  };

  const handleDragStart = (event: DragStartEvent) => {
    if (readonly) return;
    setActiveRowId(String(event.active.id));
  };

  const handleDragEnd = (event: DragEndEvent) => {
    setActiveRowId(null);
    if (readonly) return;
    const { active, over } = event;
    if (!over) return;
    const rowId = String(active.id);
    const targetKey = String(over.id);
    const col = columns.find((c) => c.key === targetKey);
    if (!col) return;
    const row = rows.find((r) => r.id === rowId);
    if (!row || getRowGroupKey(row) === targetKey) return;
    onMoveRowGroup(rowId, groupProp.id, col.rawVal);
  };

  const previewProps = schema.filter((p) => p.type !== 'title' && p.id !== groupProp.id).slice(0, 3);
  const activeRow = activeRowId ? rows.find((r) => r.id === activeRowId) || null : null;

  return (
    <DndContext
      sensors={sensors}
      onDragStart={handleDragStart}
      onDragEnd={handleDragEnd}
      onDragCancel={() => setActiveRowId(null)}
    >
      <div className="flex gap-3.5 overflow-x-auto pb-3">
        {columns.map((col) => {
          const colRows = rows.filter((r) => getRowGroupKey(r) === col.key);
          return (
            <KanbanColumn
              key={col.key}
              colKey={col.key}
              label={col.label}
              color={col.color}
              count={colRows.length}
              readonly={readonly}
              addCardTitle={t('kanban.addCardTitle')}
              onCreate={() => onCreateRowWithGroup(groupProp.id, col.rawVal)}
            >
              {colRows.map((row) => (
                <KanbanCard
                  key={row.id}
                  row={row}
                  readonly={readonly}
                  previewProps={previewProps}
                  schema={schema}
                  relatedDatabases={relatedDatabases}
                  untitledLabel={t('common.untitled')}
                  onOpen={() => onOpenRow(row)}
                />
              ))}
            </KanbanColumn>
          );
        })}
      </div>

      <DragOverlay dropAnimation={{ duration: 180, easing: 'cubic-bezier(0.18, 0.67, 0.6, 1.22)' }}>
        {activeRow ? (
          <div className="w-68 rotate-[1.5deg] scale-[1.02] cursor-grabbing">
            <KanbanCardBody
              row={activeRow}
              previewProps={previewProps}
              schema={schema}
              relatedDatabases={relatedDatabases}
              untitledLabel={t('common.untitled')}
              elevated
            />
          </div>
        ) : null}
      </DragOverlay>
    </DndContext>
  );
};

const KanbanColumn: React.FC<{
  colKey: string;
  label: string;
  color?: string;
  count: number;
  readonly?: boolean;
  addCardTitle: string;
  onCreate: () => void;
  children: React.ReactNode;
}> = ({ colKey, label, color, count, readonly, addCardTitle, onCreate, children }) => {
  const { setNodeRef, isOver } = useDroppable({ id: colKey });
  return (
    <div
      ref={setNodeRef}
      className={`w-72 shrink-0 rounded-xl p-2.5 flex flex-col gap-2 border transition ${
        isOver
          ? 'bg-blue-50/70 dark:bg-blue-950/30 border-blue-300 dark:border-blue-700'
          : 'bg-slate-50/80 dark:bg-zinc-900/60 border-slate-200/70 dark:border-zinc-800'
      }`}
    >
      <div className="flex items-center justify-between px-1 py-0.5">
        <div className="flex items-center gap-2">
          <span className={`px-2 py-0.5 rounded-full text-xs font-medium ${getOptionColorClass(color)}`}>
            {label}
          </span>
          <span className="text-xs text-slate-400">{count}</span>
        </div>
        {!readonly && (
          <button
            type="button"
            onClick={onCreate}
            className="p-1 rounded hover:bg-slate-200/70 dark:hover:bg-zinc-800 text-slate-400"
            title={addCardTitle}
          >
            <Plus className="w-3.5 h-3.5" />
          </button>
        )}
      </div>
      <div className="space-y-2 min-h-16">{children}</div>
    </div>
  );
};

const KanbanCardBody: React.FC<{
  row: Page;
  previewProps: PropertySchema[];
  schema: PropertySchema[];
  relatedDatabases: Record<string, DatabaseFull>;
  untitledLabel: string;
  elevated?: boolean;
}> = ({ row, previewProps, schema, relatedDatabases, untitledLabel, elevated }) => (
  <div
    className={`rounded-xl border p-3 space-y-2 transition ${
      elevated
        ? 'border-blue-400 dark:border-blue-500 bg-white dark:bg-zinc-900 shadow-2xl ring-2 ring-blue-500/30'
        : 'border-slate-200 dark:border-zinc-700/80 bg-white dark:bg-zinc-900 shadow-xs hover:shadow-md'
    }`}
  >
    <div className="text-sm font-medium flex items-start gap-1.5">
      <span>{row.icon || '📄'}</span>
      <span className="line-clamp-2">{row.title || untitledLabel}</span>
    </div>
    <div className="flex flex-wrap gap-1.5">
      {previewProps.map((p) => {
        const text = formatCellString(row, p, schema, relatedDatabases);
        if (!text) return null;
        return (
          <span
            key={p.id}
            className="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-zinc-800 text-[11px] text-slate-600 dark:text-zinc-300 truncate max-w-full"
          >
            {p.name}: {text}
          </span>
        );
      })}
    </div>
  </div>
);

const KanbanCard: React.FC<{
  row: Page;
  readonly?: boolean;
  previewProps: PropertySchema[];
  schema: PropertySchema[];
  relatedDatabases: Record<string, DatabaseFull>;
  untitledLabel: string;
  onOpen: () => void;
}> = ({ row, readonly, previewProps, schema, relatedDatabases, untitledLabel, onOpen }) => {
  const { attributes, listeners, setNodeRef, isDragging } = useDraggable({
    id: row.id,
    disabled: readonly,
  });

  return (
    <div
      ref={setNodeRef}
      {...attributes}
      {...listeners}
      onClick={() => {
        if (!isDragging) onOpen();
      }}
      className={`cursor-pointer ${isDragging ? 'opacity-35' : ''}`}
    >
      <KanbanCardBody
        row={row}
        previewProps={previewProps}
        schema={schema}
        relatedDatabases={relatedDatabases}
        untitledLabel={untitledLabel}
      />
    </div>
  );
};
