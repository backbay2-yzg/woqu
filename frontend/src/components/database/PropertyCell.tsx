import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Check, ExternalLink, Plus, Sparkles, X } from 'lucide-react';
import { api } from '@/lib/api';
import { formatLocalDateTime } from '@/lib/format';
import { evaluateFormula } from '@/lib/formula';
import { isSafeHref } from '@/lib/markdown';
import { computeRollup } from '@/lib/rollup';
import { useAppStore } from '@/stores/appStore';
import { toast } from '@/stores/toastStore';
import type { DatabaseFull, Page, PropertyOption, PropertySchema } from '@/types';
import { buildRelatedDBMap, getOptionColorClass } from './dbHelpers';

interface PropertyCellProps {
  dbId: string;
  row: Page;
  prop: PropertySchema;
  schema: PropertySchema[];
  relatedDatabases: Record<string, DatabaseFull>;
  readonly?: boolean;
  onUpdateCell: (propId: string, value: unknown, newSchemaOption?: PropertyOption) => void;
  onOpenRow?: () => void;
  onRefreshAutofill?: (rowId: string, propId: string) => Promise<void>;
}

export const PropertyCell: React.FC<PropertyCellProps> = ({
  row,
  prop,
  schema,
  relatedDatabases,
  readonly,
  onUpdateCell,
  onOpenRow,
  onRefreshAutofill,
}) => {
  const loadDatabaseFull = useAppStore((s) => s.loadDatabaseFull);
  const value = prop.type === 'title' ? (row.properties[prop.id] as string) || row.title : row.properties[prop.id];
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(value == null ? '' : String(value));
  const [dropdownOpen, setDropdownOpen] = useState(false);
  const [dropdownPos, setDropdownPos] = useState<{ top: number; left: number; placeAbove: boolean }>({
    top: 0,
    left: 0,
    placeAbove: false,
  });
  const [newOptText, setNewOptText] = useState('');
  const [autofilling, setAutofilling] = useState(false);
  const [uploadingFile, setUploadingFile] = useState(false);

  const triggerRef = useRef<HTMLDivElement | null>(null);
  const dropdownRef = useRef<HTMLDivElement | null>(null);
  const cancelEditRef = useRef(false);

  useEffect(() => {
    setDraft(value == null ? '' : String(value));
  }, [value]);

  useEffect(() => {
    if (!readonly && prop.type === 'relation' && prop.relation_database_id && !relatedDatabases[prop.relation_database_id]) {
      void loadDatabaseFull(prop.relation_database_id);
    }
  }, [readonly, prop.type, prop.relation_database_id, relatedDatabases, loadDatabaseFull]);

  useLayoutEffect(() => {
    if (!dropdownOpen) return;
    const updatePosition = () => {
      const el = triggerRef.current;
      if (!el) return;
      const rect = el.getBoundingClientRect();
      const spaceBelow = window.innerHeight - rect.bottom;
      const placeAbove = spaceBelow < 220 && rect.top > 220;
      const menuWidth = prop.type === 'relation' ? 224 : 192;
      const left = Math.max(8, Math.min(rect.left, window.innerWidth - menuWidth - 8));
      const top = placeAbove ? rect.top - 4 : rect.bottom + 4;
      setDropdownPos({ top, left, placeAbove });
    };
    updatePosition();
    window.addEventListener('resize', updatePosition);
    window.addEventListener('scroll', updatePosition, true);
    return () => {
      window.removeEventListener('resize', updatePosition);
      window.removeEventListener('scroll', updatePosition, true);
    };
  }, [dropdownOpen, prop.type]);

  useEffect(() => {
    if (!dropdownOpen) return;
    const onMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (triggerRef.current?.contains(target) || dropdownRef.current?.contains(target)) {
        return;
      }
      setDropdownOpen(false);
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setDropdownOpen(false);
    };
    document.addEventListener('mousedown', onMouseDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [dropdownOpen]);

  if (prop.type === 'title') {
    return (
      <div className="flex items-center justify-between gap-2 group min-w-0">
        {editing && !readonly ? (
          <input
            autoFocus
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onBlur={() => {
              setEditing(false);
              if (cancelEditRef.current) {
                cancelEditRef.current = false;
                return;
              }
              const nextTitle = draft.trim() || '无标题';
              if (nextTitle !== String(value || '无标题')) {
                onUpdateCell(prop.id, nextTitle);
              }
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                e.currentTarget.blur();
              } else if (e.key === 'Escape') {
                cancelEditRef.current = true;
                setDraft(value == null ? '' : String(value));
                setEditing(false);
              }
            }}
            className="w-full bg-white dark:bg-zinc-900 border border-blue-400 rounded px-1.5 py-0.5 text-sm outline-none"
          />
        ) : (
          <div className="flex items-center gap-1.5 min-w-0 flex-1">
            <button
              type="button"
              onClick={() => (!readonly ? setEditing(true) : onOpenRow?.())}
              title={!readonly ? '点击重命名，右侧「打开」查看详情' : '查看详情'}
              className="text-sm font-medium text-left truncate hover:text-blue-600 dark:hover:text-blue-400 transition"
            >
              <span className="mr-1.5">{row.icon || '📄'}</span>
              {String(value || '无标题')}
            </button>
            {onOpenRow && (
              <button
                type="button"
                onClick={onOpenRow}
                className="opacity-0 group-hover:opacity-100 focus:opacity-100 shrink-0 px-1.5 py-0.5 rounded text-[10px] border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-800 text-slate-500 hover:text-slate-800 dark:hover:text-zinc-100 transition"
              >
                打开
              </button>
            )}
          </div>
        )}
      </div>
    );
  }

  if (prop.type === 'checkbox') {
    const checked = Boolean(value);
    return (
      <button
        type="button"
        disabled={readonly}
        onClick={() => onUpdateCell(prop.id, !checked)}
        className={`w-5 h-5 rounded border flex items-center justify-center transition ${
          checked
            ? 'bg-blue-600 border-blue-600 text-white'
            : 'border-slate-300 dark:border-zinc-600 hover:border-blue-400'
        }`}
      >
        {checked && <Check className="w-3.5 h-3.5" />}
      </button>
    );
  }

  if (prop.type === 'formula') {
    const relMap = buildRelatedDBMap(relatedDatabases);
    const res = evaluateFormula(prop.formula_expression || '', {
      row,
      schema,
      allDatabases: relMap,
      resolveRollup: (rp, visiting) => computeRollup(row, rp, schema, relMap, visiting).raw,
    });
    return (
      <span
        className={`text-xs font-mono px-1.5 py-0.5 rounded ${
          res.error
            ? 'bg-rose-50 text-rose-600 dark:bg-rose-950/50 dark:text-rose-300'
            : 'text-slate-700 dark:text-zinc-200'
        }`}
      >
        {res.formatted || '—'}
      </span>
    );
  }

  if (prop.type === 'rollup') {
    const res = computeRollup(row, prop, schema, buildRelatedDBMap(relatedDatabases));
    return <span className="text-xs font-medium text-slate-700 dark:text-zinc-200">{res.formatted}</span>;
  }

  if (prop.type === 'created_time' || prop.type === 'updated_time') {
    const raw = prop.type === 'created_time' ? row.created_at : row.updated_at;
    return <span className="text-xs text-slate-400">{formatLocalDateTime(raw)}</span>;
  }

  if (prop.type === 'select' || prop.type === 'multi_select') {
    const isMulti = prop.type === 'multi_select';
    const selected: string[] = isMulti
      ? Array.isArray(value)
        ? (value as string[])
        : []
      : value
        ? [String(value)]
        : [];
    const options = prop.options || [];

    return (
      <div ref={triggerRef} className="relative">
        <div
          onClick={() => !readonly && setDropdownOpen((v) => !v)}
          className="flex flex-wrap items-center gap-1 min-h-6 cursor-pointer"
        >
          {selected.length === 0 && <span className="text-xs text-slate-300 dark:text-zinc-600">—</span>}
          {selected.map((s) => {
            const opt = options.find((o) => o.name === s);
            return (
              <span
                key={s}
                className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-xs font-medium ${getOptionColorClass(opt?.color)}`}
              >
                {s}
              </span>
            );
          })}
        </div>

        {dropdownOpen &&
          !readonly &&
          createPortal(
            <div
              ref={dropdownRef}
              style={{
                position: 'fixed',
                top: dropdownPos.top,
                left: dropdownPos.left,
                transform: dropdownPos.placeAbove ? 'translateY(-100%)' : undefined,
              }}
              className="z-[60] w-48 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl p-2 space-y-1.5"
            >
              <div className="max-h-40 overflow-y-auto space-y-1">
                {options.map((opt) => {
                  const active = selected.includes(opt.name);
                  return (
                    <button
                      key={opt.id}
                      type="button"
                      onClick={() => {
                        if (isMulti) {
                          const next = active
                            ? selected.filter((x) => x !== opt.name)
                            : [...selected, opt.name];
                          onUpdateCell(prop.id, next);
                        } else {
                          onUpdateCell(prop.id, active ? '' : opt.name);
                          setDropdownOpen(false);
                        }
                      }}
                      className="w-full flex items-center justify-between px-2 py-1 rounded hover:bg-slate-100 dark:hover:bg-zinc-800 text-xs"
                    >
                      <span className={`px-2 py-0.5 rounded-full ${getOptionColorClass(opt.color)}`}>{opt.name}</span>
                      {active && <Check className="w-3.5 h-3.5 text-blue-600" />}
                    </button>
                  );
                })}
              </div>
              <div className="flex gap-1 pt-1 border-t border-slate-100 dark:border-zinc-800">
                <input
                  value={newOptText}
                  onChange={(e) => setNewOptText(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229 && newOptText.trim()) {
                      e.preventDefault();
                      const name = newOptText.trim();
                      const existing = options.find((o) => o.name === name);
                      if (existing) {
                        if (isMulti) {
                          if (!selected.includes(existing.name)) {
                            onUpdateCell(prop.id, [...selected, existing.name]);
                          }
                        } else {
                          onUpdateCell(prop.id, existing.name);
                          setDropdownOpen(false);
                        }
                        setNewOptText('');
                        return;
                      }
                      const colors = ['blue', 'green', 'purple', 'orange', 'pink', 'cyan'];
                      const newOpt: PropertyOption = {
                        id: `opt_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
                        name,
                        color: colors[options.length % colors.length],
                      };
                      onUpdateCell(prop.id, isMulti ? [...selected, newOpt.name] : newOpt.name, newOpt);
                      setNewOptText('');
                      if (!isMulti) setDropdownOpen(false);
                    }
                  }}
                  placeholder="新增选项..."
                  className="flex-1 min-w-0 text-xs px-2 py-1 rounded border border-slate-200 dark:border-zinc-700 bg-transparent outline-none"
                />
                <button
                  type="button"
                  onClick={() => setDropdownOpen(false)}
                  className="p-1 text-slate-400 hover:text-slate-600"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>,
            document.body,
          )}
      </div>
    );
  }

  if (prop.type === 'relation') {
    const linkedIDs = Array.isArray(value) ? (value as string[]) : [];
    const targetDB = prop.relation_database_id ? relatedDatabases[prop.relation_database_id] : undefined;
    const targetRows = targetDB?.rows || [];

    return (
      <div ref={triggerRef} className="relative">
        <div
          onClick={() => !readonly && setDropdownOpen((v) => !v)}
          className="flex flex-wrap items-center gap-1 min-h-6 cursor-pointer"
        >
          {linkedIDs.length === 0 && <span className="text-xs text-slate-300 dark:text-zinc-600">+ 关联</span>}
          {linkedIDs.map((id) => {
            const matched = targetRows.find((r) => r.id === id);
            return (
              <span
                key={id}
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-slate-100 dark:bg-zinc-800 text-xs font-medium border border-slate-200 dark:border-zinc-700"
              >
                <span>{matched?.icon || '📄'}</span>
                <span className="truncate max-w-28">{matched?.title || id.slice(0, 6)}</span>
              </span>
            );
          })}
        </div>

        {dropdownOpen &&
          !readonly &&
          createPortal(
            <div
              ref={dropdownRef}
              style={{
                position: 'fixed',
                top: dropdownPos.top,
                left: dropdownPos.left,
                transform: dropdownPos.placeAbove ? 'translateY(-100%)' : undefined,
              }}
              className="z-[60] w-56 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl p-2 space-y-1"
            >
              <div className="flex items-center justify-between text-[11px] text-slate-400 px-1">
                <span className="truncate">关联：{targetDB?.database.title || '目标库'}</span>
                <button type="button" onClick={() => setDropdownOpen(false)}>
                  <X className="w-3.5 h-3.5" />
                </button>
              </div>
              <div className="max-h-44 overflow-y-auto space-y-0.5">
                {targetRows.length === 0 ? (
                  <div className="text-xs text-slate-400 p-2 text-center">目标库暂无记录</div>
                ) : (
                  targetRows.map((tr) => {
                    const active = linkedIDs.includes(tr.id);
                    return (
                      <button
                        key={tr.id}
                        type="button"
                        onClick={() => {
                          const next = active
                            ? linkedIDs.filter((x) => x !== tr.id)
                            : [...linkedIDs, tr.id];
                          onUpdateCell(prop.id, next);
                        }}
                        className="w-full flex items-center justify-between px-2 py-1 rounded hover:bg-slate-100 dark:hover:bg-zinc-800 text-xs text-left"
                      >
                        <span className="truncate">{tr.title}</span>
                        {active && <Check className="w-3.5 h-3.5 text-blue-600 shrink-0" />}
                      </button>
                    );
                  })
                )}
              </div>
            </div>,
            document.body,
          )}
      </div>
    );
  }

  if (prop.type === 'ai_autofill') {
    const str = value == null ? '' : String(value);
    return (
      <div className="flex items-center justify-between gap-2 group">
        <span className="text-xs text-slate-700 dark:text-zinc-200 line-clamp-2 flex-1">
          {str || <span className="text-slate-300 dark:text-zinc-600">待生成</span>}
        </span>
        {!readonly && onRefreshAutofill && (
          <button
            type="button"
            disabled={autofilling}
            onClick={async () => {
              setAutofilling(true);
              try {
                await onRefreshAutofill(row.id, prop.id);
              } catch {
                // error surfaced by container
              } finally {
                setAutofilling(false);
              }
            }}
            title="AI 生成此单元格"
            className="opacity-70 group-hover:opacity-100 p-1 rounded hover:bg-purple-100 dark:hover:bg-purple-950/60 text-purple-600 dark:text-purple-300 shrink-0"
          >
            <Sparkles className={`w-3.5 h-3.5 ${autofilling ? 'animate-spin' : ''}`} />
          </button>
        )}
      </div>
    );
  }

  if (prop.type === 'date') {
    return (
      <input
        type="date"
        disabled={readonly}
        value={draft ? draft.slice(0, 10) : ''}
        onChange={(e) => {
          setDraft(e.target.value);
          onUpdateCell(prop.id, e.target.value);
        }}
        className="bg-transparent text-xs text-slate-700 dark:text-zinc-200 outline-none cursor-pointer"
      />
    );
  }

  if (prop.type === 'files') {
    const urlStr = typeof value === 'string' ? value : '';
    const safeFileHref = isSafeHref(urlStr) ? urlStr.trim() : null;
    return (
      <div className="flex items-center gap-1.5">
        {safeFileHref ? (
          <a
            href={safeFileHref}
            target="_blank"
            rel="noopener noreferrer"
            className="text-xs text-blue-600 underline truncate max-w-32"
          >
            查看附件
          </a>
        ) : urlStr ? (
          <span className="text-xs text-slate-400">无效附件链接</span>
        ) : (
          <span className="text-xs text-slate-300 dark:text-zinc-600">—</span>
        )}
        {!readonly && (
          <label className={`cursor-pointer p-1 rounded hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-400 ${uploadingFile ? 'opacity-50 pointer-events-none' : ''}`}>
            <Plus className="w-3 h-3" />
            <input
              type="file"
              disabled={uploadingFile}
              className="hidden"
              onChange={async (e) => {
                const f = e.target.files?.[0];
                e.target.value = '';
                if (!f) return;
                setUploadingFile(true);
                try {
                  const uploaded = await api.uploadAsset(f, row.id);
                  onUpdateCell(prop.id, uploaded.url);
                } catch (err) {
                  toast.error(err instanceof Error ? err.message : '附件上传失败');
                } finally {
                  setUploadingFile(false);
                }
              }}
            />
          </label>
        )}
      </div>
    );
  }

  if (prop.type === 'number') {
    const numDisplay =
      value === null || value === undefined || value === ''
        ? '—'
        : prop.number_format === 'currency'
          ? `¥${Number(value).toLocaleString()}`
          : prop.number_format === 'percent'
            ? `${value}%`
            : String(value);
    return editing && !readonly ? (
      <input
        autoFocus
        type="number"
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          setEditing(false);
          if (cancelEditRef.current) {
            cancelEditRef.current = false;
            return;
          }
          const trimmed = draft.trim();
          const nextNum = trimmed === '' ? null : Number(trimmed);
          if (nextNum !== null && !Number.isFinite(nextNum)) {
            setDraft(value == null ? '' : String(value));
            return;
          }
          const curNum = value === null || value === undefined || value === '' ? null : Number(value);
          if (nextNum !== curNum) {
            onUpdateCell(prop.id, nextNum);
          }
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.currentTarget.blur();
          } else if (e.key === 'Escape') {
            cancelEditRef.current = true;
            setDraft(value == null ? '' : String(value));
            setEditing(false);
          }
        }}
        className="w-24 rounded border border-blue-400 bg-white dark:bg-zinc-900 px-1.5 py-0.5 text-xs outline-none"
      />
    ) : (
      <div
        onClick={() => !readonly && setEditing(true)}
        className="text-xs text-slate-700 dark:text-zinc-200 cursor-text min-h-5 flex items-center"
      >
        {numDisplay}
      </div>
    );
  }

  const trimmedDraft = draft.trim();
  const safeHref = isSafeHref(trimmedDraft)
    ? trimmedDraft
    : !/^[a-z][a-z0-9+.-]*:/i.test(trimmedDraft) && isSafeHref(`https://${trimmedDraft}`)
      ? `https://${trimmedDraft}`
      : null;

  // Default: text, url, email, phone, person
  return editing && !readonly ? (
    <input
      autoFocus
      type="text"
      value={draft}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => {
        setEditing(false);
        if (cancelEditRef.current) {
          cancelEditRef.current = false;
          return;
        }
        if (draft !== String(value ?? '')) {
          onUpdateCell(prop.id, draft);
        }
      }}
      onKeyDown={(e) => {
        if (e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229) {
          e.currentTarget.blur();
        } else if (e.key === 'Escape') {
          cancelEditRef.current = true;
          setDraft(value == null ? '' : String(value));
          setEditing(false);
        }
      }}
      className="w-full rounded border border-blue-400 bg-white dark:bg-zinc-900 px-1.5 py-0.5 text-xs outline-none"
    />
  ) : (
    <div
      onClick={() => !readonly && setEditing(true)}
      className="text-xs text-slate-700 dark:text-zinc-200 cursor-text min-h-5 flex items-center gap-1 truncate"
    >
      {prop.type === 'url' && draft && safeHref ? (
        <a
          href={safeHref}
          target="_blank"
          rel="noopener noreferrer"
          onClick={(e) => e.stopPropagation()}
          className="text-blue-600 dark:text-blue-400 hover:underline inline-flex items-center gap-1 truncate"
        >
          <span className="truncate">{draft}</span>
          <ExternalLink className="w-3 h-3 shrink-0" />
        </a>
      ) : (
        <span className="truncate">{draft || <span className="text-slate-300 dark:text-zinc-600">—</span>}</span>
      )}
    </div>
  );
};
