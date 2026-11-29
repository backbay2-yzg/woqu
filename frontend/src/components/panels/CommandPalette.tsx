import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Database, FilePlus, Moon, Network, Search, Sun, X } from 'lucide-react';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useAppStore } from '@/stores/appStore';
import { toast } from '@/stores/toastStore';
import type { SearchResult } from '@/types';

interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  onNavigatePage: (pageId: string) => void;
}

interface PaletteEntry {
  key: string;
  run: () => void | Promise<void>;
}

export const CommandPalette: React.FC<CommandPaletteProps> = ({ open, onClose, onNavigatePage }) => {
  const { t } = useI18n();
  const allPages = useAppStore((s) => s.allPages);
  const resolvedTheme = useAppStore((s) => s.resolvedTheme);
  const toggleTheme = useAppStore((s) => s.toggleTheme);
  const createPage = useAppStore((s) => s.createPage);
  const createDatabasePage = useAppStore((s) => s.createDatabasePage);
  const setModal = useAppStore((s) => s.setModal);

  const [query, setQuery] = useState('');
  const [results, setResults] = useState<SearchResult[]>([]);
  const [loading, setLoading] = useState(false);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const activeItemRef = useRef<HTMLButtonElement | null>(null);

  const recentPages = useMemo(() => allPages.slice(0, 8), [allPages]);

  const entries = useMemo<PaletteEntry[]>(() => {
    if (query.trim()) {
      return results.map((r) => ({
        key: r.page_id,
        run: () => {
          onNavigatePage(r.page_id);
          onClose();
        },
      }));
    }
    const quick: PaletteEntry[] = [
      {
        key: '__new_page',
        run: async () => {
          onClose();
          try {
            const p = await createPage();
            onNavigatePage(p.id);
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('workspace.errCreateDoc'));
          }
        },
      },
      {
        key: '__new_db',
        run: async () => {
          onClose();
          try {
            const full = await createDatabasePage();
            if (full.database.page_id) onNavigatePage(full.database.page_id);
          } catch (err) {
            toast.error(err instanceof Error ? err.message : t('sidebar.errCreateDb'));
          }
        },
      },
      {
        key: '__graph',
        run: () => {
          onClose();
          setModal('graphViewOpen', true);
        },
      },
      {
        key: '__theme',
        run: () => {
          toggleTheme();
          onClose();
        },
      },
    ];
    return [
      ...quick,
      ...recentPages.map((p) => ({
        key: `recent-${p.id}`,
        run: () => {
          onNavigatePage(p.id);
          onClose();
        },
      })),
    ];
  }, [query, results, recentPages, createPage, createDatabasePage, onNavigatePage, onClose, setModal, toggleTheme]);

  useEffect(() => {
    setSelectedIndex(0);
  }, [query, results, open]);

  useEffect(() => {
    activeItemRef.current?.scrollIntoView({ block: 'nearest' });
  }, [selectedIndex, entries.length]);

  useEffect(() => {
    if (!open) return;
    setQuery('');
    setResults([]);
    setLoading(false);
    setSelectedIndex(0);
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  useEffect(() => {
    if (!open) return;
    const q = query.trim();
    if (!q) {
      setResults([]);
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    const timer = window.setTimeout(async () => {
      try {
        const res = await api.searchPages(q, 15);
        if (!cancelled) setResults(res);
      } catch {
        if (!cancelled) setResults([]);
      } finally {
        if (!cancelled) setLoading(false);
      }
    }, 180);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [query, open]);

  if (!open) return null;

  const handleInputKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (entries.length === 0) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setSelectedIndex((i) => (i + 1) % entries.length);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setSelectedIndex((i) => (i + entries.length - 1) % entries.length);
    } else if (e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229) {
      e.preventDefault();
      const chosen = entries[selectedIndex];
      if (chosen) void chosen.run();
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('cmd.ariaLabel')}
      className="fixed inset-0 z-50 bg-black/45 backdrop-blur-xs flex items-start justify-center pt-[12vh] p-4"
      onClick={onClose}
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-xl rounded-2xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-2xl overflow-hidden"
      >
        <div className="flex items-center gap-2.5 px-4 py-3 border-b border-slate-200 dark:border-zinc-800">
          <Search className="w-4 h-4 text-slate-400 shrink-0" />
          <input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={handleInputKeyDown}
            placeholder={t('cmd.placeholder')}
            className="flex-1 bg-transparent text-sm outline-none"
          />
          <button
            type="button"
            onClick={onClose}
            aria-label={t('cmd.closeAria')}
            className="p-1 text-slate-400 hover:text-slate-600"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="max-h-96 overflow-y-auto p-2 space-y-2">
          {query.trim() ? (
            loading ? (
              <div className="p-6 text-center text-xs text-slate-400">{t('cmd.searching')}</div>
            ) : results.length === 0 ? (
              <div className="p-6 text-center text-xs text-slate-400">{t('cmd.noResults')}</div>
            ) : (
              <div className="space-y-1">
                <div className="px-2.5 py-1 text-[11px] text-slate-400 font-medium">{t('cmd.searchResults')}</div>
                {results.map((r, idx) => (
                  <button
                    key={r.page_id}
                    ref={idx === selectedIndex ? activeItemRef : undefined}
                    type="button"
                    onMouseEnter={() => setSelectedIndex(idx)}
                    onClick={() => void entries[idx]?.run()}
                    className={`w-full text-left px-3 py-2 rounded-xl transition space-y-0.5 ${
                      idx === selectedIndex
                        ? 'bg-blue-50 dark:bg-blue-950/50 text-blue-700 dark:text-blue-200'
                        : 'hover:bg-slate-100 dark:hover:bg-zinc-800'
                    }`}
                  >
                    <div className="text-sm font-medium flex items-center gap-2">
                      <span>{r.icon || '📄'}</span>
                      <span className="truncate">{r.title}</span>
                    </div>
                    {r.snippet && (
                      <div className="text-xs text-slate-500 dark:text-zinc-400 line-clamp-2 pl-6">
                        {r.snippet}
                      </div>
                    )}
                  </button>
                ))}
              </div>
            )
          ) : (
            <>
              <div className="space-y-0.5">
                <div className="px-2.5 py-1 text-[11px] text-slate-400 font-medium">{t('cmd.quickActions')}</div>
                {[
                  {
                    idx: 0,
                    icon: <FilePlus className="w-4 h-4 text-blue-500" />,
                    label: t('cmd.newBlankPage'),
                  },
                  {
                    idx: 1,
                    icon: <Database className="w-4 h-4 text-emerald-500" />,
                    label: t('cmd.newDatabase'),
                  },
                  {
                    idx: 2,
                    icon: <Network className="w-4 h-4 text-purple-500" />,
                    label: t('cmd.openGraph'),
                  },
                  {
                    idx: 3,
                    icon:
                      resolvedTheme === 'dark' ? (
                        <Sun className="w-4 h-4 text-amber-500" />
                      ) : (
                        <Moon className="w-4 h-4 text-indigo-500" />
                      ),
                    label: resolvedTheme === 'dark' ? t('cmd.switchToLight') : t('cmd.switchToDark'),
                  },
                ].map((act) => (
                  <button
                    key={act.idx}
                    ref={act.idx === selectedIndex ? activeItemRef : undefined}
                    type="button"
                    onMouseEnter={() => setSelectedIndex(act.idx)}
                    onClick={() => void entries[act.idx]?.run()}
                    className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-xl text-xs transition ${
                      act.idx === selectedIndex
                        ? 'bg-blue-50 dark:bg-blue-950/50 text-blue-700 dark:text-blue-200'
                        : 'hover:bg-slate-100 dark:hover:bg-zinc-800'
                    }`}
                  >
                    {act.icon}
                    <span>{act.label}</span>
                  </button>
                ))}
              </div>

              {recentPages.length > 0 && (
                <div className="space-y-0.5 pt-2 border-t border-slate-100 dark:border-zinc-800">
                  <div className="px-2.5 py-1 text-[11px] text-slate-400 font-medium">{t('cmd.recentEdited')}</div>
                  {recentPages.map((p, i) => {
                    const idx = 4 + i;
                    return (
                      <button
                        key={p.id}
                        ref={idx === selectedIndex ? activeItemRef : undefined}
                        type="button"
                        onMouseEnter={() => setSelectedIndex(idx)}
                        onClick={() => void entries[idx]?.run()}
                        className={`w-full flex items-center gap-2.5 px-3 py-1.5 rounded-xl text-xs transition ${
                          idx === selectedIndex
                            ? 'bg-blue-50 dark:bg-blue-950/50 text-blue-700 dark:text-blue-200'
                            : 'hover:bg-slate-100 dark:hover:bg-zinc-800'
                        }`}
                      >
                        <span>{p.icon || (p.is_database ? '🗃️' : '📄')}</span>
                        <span className="truncate">{p.title}</span>
                      </button>
                    );
                  })}
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
};
