import React, { Suspense, lazy, useEffect, useRef, useState } from 'react';
import { BrowserRouter, Route, Routes, useLocation, useNavigate, useParams } from 'react-router-dom';
import {
  AlertCircle,
  AlertTriangle,
  Archive,
  History,
  Link2,
  ListOrdered,
  Maximize2,
  Menu,
  Minimize2,
  RefreshCw,
  Share2,
  Sparkles,
  Star,
  Tag,
} from 'lucide-react';
import { api, ApiError } from '@/lib/api';
import { formatLocalDateTime } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import { markdownToTipTapNodes } from '@/lib/markdown';
import { useAppStore } from '@/stores/appStore';
import { toast } from '@/stores/toastStore';
import type { TipTapJSON } from '@/types';
import { AuthPages } from './components/auth/AuthPages';
import { ErrorBoundary } from './components/common/ErrorBoundary';
import { ToastContainer } from './components/common/Toast';
import { Sidebar } from './components/layout/Sidebar';
import { BlockEditor } from './components/editor/BlockEditor';
import { AiSummaryCard } from './components/editor/AiSummaryCard';
import { TocPanel } from './components/panels/TocPanel';
import { BacklinksPanel } from './components/panels/BacklinksPanel';
import { CommandPalette } from './components/panels/CommandPalette';

const DatabaseContainer = lazy(() =>
  import('./components/database/DatabaseContainer').then((m) => ({ default: m.DatabaseContainer })),
);
const AiSidebar = lazy(() =>
  import('./components/ai/AiSidebar').then((m) => ({ default: m.AiSidebar })),
);

const PublicSharePage = lazy(() =>
  import('./components/public/PublicSharePage').then((m) => ({ default: m.PublicSharePage })),
);
const GraphView = lazy(() =>
  import('./components/panels/GraphView').then((m) => ({ default: m.GraphView })),
);
const VersionHistoryModal = lazy(() =>
  import('./components/panels/VersionHistoryModal').then((m) => ({ default: m.VersionHistoryModal })),
);
const TemplatesModal = lazy(() =>
  import('./components/panels/TemplatesModal').then((m) => ({ default: m.TemplatesModal })),
);
const WebClipperModal = lazy(() =>
  import('./components/panels/WebClipperModal').then((m) => ({ default: m.WebClipperModal })),
);
const ShareModal = lazy(() =>
  import('./components/panels/ShareModal').then((m) => ({ default: m.ShareModal })),
);
const ImportExportModal = lazy(() =>
  import('./components/panels/ImportExportModal').then((m) => ({ default: m.ImportExportModal })),
);
const TrashModal = lazy(() =>
  import('./components/panels/TrashModal').then((m) => ({ default: m.TrashModal })),
);
const SettingsModal = lazy(() =>
  import('./components/panels/SettingsModal').then((m) => ({ default: m.SettingsModal })),
);

const PAGE_ICONS = ['📄', '📝', '🚀', '💡', '📚', '🧠', '✅', '📋', '🔥', '🌟', '🛠️', '🎯'];

const WorkspaceView: React.FC = () => {
  const { t } = useI18n();
  const { pageId } = useParams();
  const location = useLocation();
  const navigate = useNavigate();

  const authStatus = useAppStore((s) => s.authStatus);
  const authLoading = useAppStore((s) => s.authLoading);
  const checkAuth = useAppStore((s) => s.checkAuth);
  const loadWorkspace = useAppStore((s) => s.loadWorkspace);
  const loadTree = useAppStore((s) => s.loadTree);
  const openPage = useAppStore((s) => s.openPage);
  const tree = useAppStore((s) => s.tree);
  const allPages = useAppStore((s) => s.allPages);
  const activePage = useAppStore((s) => s.activePage);
  const activeDatabase = useAppStore((s) => s.activeDatabase);
  const editorRevision = useAppStore((s) => s.editorRevision);
  const clearActivePage = useAppStore((s) => s.clearActivePage);
  const promptTemplates = useAppStore((s) => s.promptTemplates);
  const sidebarOpen = useAppStore((s) => s.sidebarOpen);
  const setSidebarOpen = useAppStore((s) => s.setSidebarOpen);
  const rightPanel = useAppStore((s) => s.rightPanel);
  const setRightPanel = useAppStore((s) => s.setRightPanel);
  const setActiveHeadings = useAppStore((s) => s.setActiveHeadings);
  const updateActivePageLocal = useAppStore((s) => s.updateActivePageLocal);
  const createPage = useAppStore((s) => s.createPage);
  const refreshActivePage = useAppStore((s) => s.refreshActivePage);
  const registerFlushPendingSave = useAppStore((s) => s.registerFlushPendingSave);

  const commandPaletteOpen = useAppStore((s) => s.commandPaletteOpen);
  const settingsOpen = useAppStore((s) => s.settingsOpen);
  const templatesOpen = useAppStore((s) => s.templatesOpen);
  const clipperOpen = useAppStore((s) => s.clipperOpen);
  const importExportOpen = useAppStore((s) => s.importExportOpen);
  const trashOpen = useAppStore((s) => s.trashOpen);
  const versionsOpen = useAppStore((s) => s.versionsOpen);
  const shareOpen = useAppStore((s) => s.shareOpen);
  const graphViewOpen = useAppStore((s) => s.graphViewOpen);
  const setModal = useAppStore((s) => s.setModal);

  const [titleDraft, setTitleDraft] = useState('');
  const [iconPickerOpen, setIconPickerOpen] = useState(false);
  const [newTag, setNewTag] = useState('');
  const [saveState, setSaveState] = useState<'saved' | 'saving' | 'error' | 'conflict'>('saved');
  const [conflictServerUpdatedAt, setConflictServerUpdatedAt] = useState<string | null>(null);
  const [pageLoadError, setPageLoadError] = useState<string | null>(null);
  const [summaryTrigger, setSummaryTrigger] = useState(0);
  const saveTimerRef = useRef<number | null>(null);
  type PendingSave = {
    pageId: string;
    patch: Record<string, unknown>;
    refreshSidebar: boolean;
  };
  const pendingSaveRef = useRef<PendingSave | null>(null);
  const lastSyncedUpdatedAtRef = useRef<{ pageId: string; updatedAt: string } | null>(null);
  const prevPageIdRef = useRef<string | undefined>(undefined);
  const prevRevisionRef = useRef<number>(editorRevision);
  const loadingPageIdRef = useRef<string | null>(null);
  const iconPickerRef = useRef<HTMLDivElement | null>(null);
  const saveStateRef = useRef(saveState);
  saveStateRef.current = saveState;

  const cancelPendingSave = () => {
    if (saveTimerRef.current !== null) {
      window.clearTimeout(saveTimerRef.current);
      saveTimerRef.current = null;
    }
    pendingSaveRef.current = null;
    setConflictServerUpdatedAt(null);
    setSaveState('saved');
  };

  const flushPendingSave = async (opts?: { keepalive?: boolean; force?: boolean }) => {
    if (saveTimerRef.current !== null) {
      window.clearTimeout(saveTimerRef.current);
      saveTimerRef.current = null;
    }
    const item = pendingSaveRef.current;
    if (!item) return;
    pendingSaveRef.current = null;
    setSaveState('saving');
    try {
      const expectedUpdatedAt =
        !opts?.force && lastSyncedUpdatedAtRef.current?.pageId === item.pageId
          ? lastSyncedUpdatedAtRef.current.updatedAt
          : undefined;
      const updated = await api.updatePage(item.pageId, item.patch, {
        keepalive: opts?.keepalive,
        expected_updated_at: expectedUpdatedAt,
      });
      if (updated?.updated_at) {
        lastSyncedUpdatedAtRef.current = { pageId: item.pageId, updatedAt: updated.updated_at };
        if (useAppStore.getState().activePage?.id === item.pageId) {
          updateActivePageLocal({ updated_at: updated.updated_at });
        }
      }
      setConflictServerUpdatedAt(null);
      if (item.refreshSidebar && !opts?.keepalive) {
        await loadTree();
      }
      if (!pendingSaveRef.current) {
        setSaveState('saved');
      }
      if (opts?.force && !opts?.keepalive) {
        toast.success(t('conflict.forceSavedToast'));
      }
    } catch (err) {
      // Preserve unsaved edits so the user can retry or force-save without data loss
      const readPending = (): PendingSave | null => pendingSaveRef.current;
      const newer = readPending();
      if (!newer) {
        pendingSaveRef.current = item;
      } else if (newer.pageId === item.pageId) {
        pendingSaveRef.current = {
          pageId: item.pageId,
          patch: { ...item.patch, ...newer.patch },
          refreshSidebar: item.refreshSidebar || newer.refreshSidebar,
        };
      }
      if (err instanceof ApiError && (err.status === 409 || err.code === 'conflict')) {
        setConflictServerUpdatedAt(err.currentUpdatedAt || null);
        setSaveState('conflict');
        if (!opts?.keepalive) {
          toast.error(t('conflict.bannerTitle'));
        }
        return;
      }
      setSaveState('error');
      if (!opts?.keepalive) {
        toast.error(
          err instanceof Error ? t('workspace.errSave', { msg: err.message }) : t('workspace.errSaveFallback'),
        );
      }
    }
  };

  const flushRef = useRef(flushPendingSave);
  flushRef.current = flushPendingSave;

  useEffect(() => {
    registerFlushPendingSave(() => flushRef.current());
    return () => registerFlushPendingSave(null);
  }, [registerFlushPendingSave]);

  useEffect(() => {
    void checkAuth();
  }, []);

  useEffect(() => {
    if (authStatus?.initialized && authStatus?.authenticated) {
      void loadWorkspace().catch((err) => {
        toast.error(err instanceof Error ? err.message : t('workspace.errLoadWorkspace'));
      });
    }
  }, [authStatus?.initialized, authStatus?.authenticated]);

  const loadPageById = (id: string) => {
    if (loadingPageIdRef.current === id) return;
    loadingPageIdRef.current = id;
    setPageLoadError(null);
    void openPage(id)
      .then(() => {
        setPageLoadError(null);
      })
      .catch((err) => {
        clearActivePage();
        if (useAppStore.getState().authStatus?.authenticated) {
          setPageLoadError(err instanceof Error ? err.message : t('workspace.loadErrorFallback'));
        }
      })
      .finally(() => {
        if (loadingPageIdRef.current === id) {
          loadingPageIdRef.current = null;
        }
      });
  };

  useEffect(() => {
    if (!authStatus?.authenticated) return;
    if (pageId) {
      if (activePage?.id !== pageId) {
        loadPageById(pageId);
      } else {
        setPageLoadError(null);
      }
    } else if (tree.length > 0 && !activePage && !pageLoadError) {
      const target = tree.find((t) => t.is_favorite) || tree[0];
      if (target) {
        navigate(`/p/${target.id}`, { replace: true });
      }
    }
  }, [pageId, tree, authStatus?.authenticated]);

  useEffect(() => {
    setTitleDraft(activePage?.title || '');
    setIconPickerOpen(false);
  }, [activePage?.id, activePage?.title]);

  useEffect(() => {
    const prevId = prevPageIdRef.current;
    const prevRev = prevRevisionRef.current;
    const nextId = activePage?.id;

    if (prevId && prevId !== nextId) {
      const pending = pendingSaveRef.current;
      if (pending && pending.pageId === prevId) {
        const stillExists = useAppStore.getState().allPages.some((p) => p.id === prevId);
        if (stillExists) {
          void flushPendingSave();
        } else {
          cancelPendingSave();
        }
      }
    } else if (prevId === nextId && prevRev !== editorRevision) {
      // Same page refreshed externally (version restore / AI insert / Agent update)
      cancelPendingSave();
    }

    if (activePage?.id && activePage.updated_at) {
      lastSyncedUpdatedAtRef.current = {
        pageId: activePage.id,
        updatedAt: activePage.updated_at,
      };
    } else if (!activePage) {
      lastSyncedUpdatedAtRef.current = null;
    }

    prevPageIdRef.current = nextId;
    prevRevisionRef.current = editorRevision;
  }, [activePage?.id, editorRevision]);

  useEffect(() => {
    const handleBeforeUnload = (e: BeforeUnloadEvent) => {
      if (pendingSaveRef.current || saveStateRef.current !== 'saved') {
        e.preventDefault();
        e.returnValue = '';
      }
    };
    const handlePageHide = () => {
      if (pendingSaveRef.current) {
        void flushRef.current({ keepalive: true });
      }
    };
    window.addEventListener('beforeunload', handleBeforeUnload);
    window.addEventListener('pagehide', handlePageHide);
    return () => {
      window.removeEventListener('beforeunload', handleBeforeUnload);
      window.removeEventListener('pagehide', handlePageHide);
      if (pendingSaveRef.current) {
        void flushRef.current({ keepalive: true });
      }
    };
  }, []);

  useEffect(() => {
    if (!location.hash.startsWith('#block-') || !activePage) return;
    const blockId = location.hash.slice('#block-'.length);
    if (!blockId) return;
    const timer = window.setTimeout(() => {
      try {
        const target = document.querySelector(`[data-block-id="${CSS.escape(blockId)}"]`);
        target?.scrollIntoView({ behavior: 'smooth', block: 'center' });
      } catch {
        // ignore invalid selector
      }
    }, 80);
    return () => window.clearTimeout(timer);
  }, [location.hash, activePage?.id, editorRevision]);

  useEffect(() => {
    if (!iconPickerOpen) return;
    const onDown = (e: MouseEvent) => {
      if (iconPickerRef.current && !iconPickerRef.current.contains(e.target as Node)) {
        setIconPickerOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setIconPickerOpen(false);
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [iconPickerOpen]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setModal('commandPaletteOpen', !useAppStore.getState().commandPaletteOpen);
      } else if ((e.metaKey || e.ctrlKey) && e.key === '\\') {
        e.preventDefault();
        setSidebarOpen(!useAppStore.getState().sidebarOpen);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  if (authLoading || !authStatus) {
    return (
      <div className="min-h-screen flex items-center justify-center text-sm text-slate-400">
        {t('common.loadingWorkspace')}
      </div>
    );
  }

  if (!authStatus.initialized || !authStatus.authenticated) {
    return <AuthPages status={authStatus} />;
  }

  const handleNavigatePage = (id: string) => {
    setModal('graphViewOpen', false);
    navigate(`/p/${id}`);
  };

  const handleClearActivePage = () => {
    cancelPendingSave();
    clearActivePage();
    navigate('/', { replace: true });
  };

  const scheduleUpdate = (patch: Record<string, unknown>, refreshSidebar = false) => {
    if (!activePage) return;
    const pid = activePage.id;
    if (pendingSaveRef.current && pendingSaveRef.current.pageId !== pid) {
      void flushPendingSave();
    }
    const prev = pendingSaveRef.current;
    pendingSaveRef.current = {
      pageId: pid,
      patch: { ...(prev?.pageId === pid ? prev.patch : {}), ...patch },
      refreshSidebar: (prev?.pageId === pid ? prev.refreshSidebar : false) || refreshSidebar,
    };
    if (saveStateRef.current === 'conflict') {
      // Keep conflict banner active until user chooses Reload Latest or Force Save
      return;
    }
    setSaveState('saving');
    if (saveTimerRef.current !== null) window.clearTimeout(saveTimerRef.current);
    saveTimerRef.current = window.setTimeout(() => {
      void flushPendingSave();
    }, 450);
  };

  const handleReloadLatest = async () => {
    if (!activePage) return;
    cancelPendingSave();
    try {
      await openPage(activePage.id);
      toast.info(t('conflict.reloadedToast'));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('workspace.loadErrorFallback'));
    }
  };

  const toggleFavorite = async () => {
    if (!activePage) return;
    const prev = activePage.is_favorite;
    const next = !prev;
    updateActivePageLocal({ is_favorite: next });
    try {
      const updated = await api.updatePage(activePage.id, { is_favorite: next });
      if (updated?.updated_at) {
        lastSyncedUpdatedAtRef.current = { pageId: activePage.id, updatedAt: updated.updated_at };
        updateActivePageLocal({ updated_at: updated.updated_at });
      }
      await loadTree();
    } catch (err) {
      updateActivePageLocal({ is_favorite: prev });
      toast.error(err instanceof Error ? err.message : t('workspace.errFavorite'));
    }
  };

  const toggleFullWidth = async () => {
    if (!activePage) return;
    const prev = activePage.is_full_width;
    const next = !prev;
    updateActivePageLocal({ is_full_width: next });
    try {
      const updated = await api.updatePage(activePage.id, { is_full_width: next });
      if (updated?.updated_at) {
        lastSyncedUpdatedAtRef.current = { pageId: activePage.id, updatedAt: updated.updated_at };
        updateActivePageLocal({ updated_at: updated.updated_at });
      }
    } catch (err) {
      updateActivePageLocal({ is_full_width: prev });
      toast.error(err instanceof Error ? err.message : t('workspace.errWidth'));
    }
  };

  return (
    <div className="h-screen w-screen overflow-hidden flex bg-white dark:bg-[#191919] text-slate-900 dark:text-[#e6e6e4]">
      <Sidebar onNavigatePage={handleNavigatePage} onClearActivePage={handleClearActivePage} />

      <div className="flex-1 min-w-0 flex flex-col h-full">
        {/* Top Bar */}
        <header className="no-print h-12 shrink-0 px-3 sm:px-4 border-b border-slate-200/80 dark:border-zinc-800 flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 min-w-0">
            {!sidebarOpen && (
              <button
                type="button"
                onClick={() => setSidebarOpen(true)}
                className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-500"
                title={t('sidebar.expand')}
              >
                <Menu className="w-4 h-4" />
              </button>
            )}
            {activePage && !graphViewOpen && (
              <div className="flex items-center gap-1.5 text-xs font-medium truncate">
                <span>{activePage.icon || (activePage.is_database ? '🗃️' : '📄')}</span>
                <span className="truncate">{activePage.title}</span>
                {saveState === 'conflict' ? (
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 ml-2 rounded-md bg-amber-100 dark:bg-amber-950/60 text-amber-800 dark:text-amber-300 text-[11px] font-medium shrink-0">
                    <AlertTriangle className="w-3 h-3" />
                    {t('topbar.conflictBadge')}
                  </span>
                ) : saveState === 'error' ? (
                  <button
                    type="button"
                    onClick={() => void flushPendingSave()}
                    className="inline-flex items-center gap-1 px-2 py-0.5 ml-2 rounded-md bg-rose-50 dark:bg-rose-950/60 text-rose-600 dark:text-rose-300 text-[11px] font-medium hover:bg-rose-100 dark:hover:bg-rose-900/60 shrink-0"
                  >
                    <AlertCircle className="w-3 h-3" />
                    {t('topbar.saveFailedRetry')}
                  </button>
                ) : (
                  <span className="hidden sm:inline text-[11px] text-slate-400 ml-2">
                    {saveState === 'saving' ? t('topbar.saving') : t('topbar.saved')}
                  </span>
                )}
              </div>
            )}
          </div>

          <div className="flex items-center gap-1 shrink-0">
            {activePage && !graphViewOpen && (
              <>
                <button
                  type="button"
                  onClick={() => void toggleFavorite()}
                  title={t('topbar.favorite')}
                  className={`p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 ${
                    activePage.is_favorite ? 'text-amber-500' : 'text-slate-400'
                  }`}
                >
                  <Star className={`w-4 h-4 ${activePage.is_favorite ? 'fill-amber-500' : ''}`} />
                </button>
                <button
                  type="button"
                  onClick={() => void toggleFullWidth()}
                  title={activePage.is_full_width ? t('topbar.standardWidth') : t('topbar.fullWidth')}
                  className="hidden sm:inline-flex p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-500"
                >
                  {activePage.is_full_width ? <Minimize2 className="w-4 h-4" /> : <Maximize2 className="w-4 h-4" />}
                </button>
                <button
                  type="button"
                  onClick={() => setModal('versionsOpen', true)}
                  title={t('topbar.versions')}
                  className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-500"
                >
                  <History className="w-4 h-4" />
                </button>
                <button
                  type="button"
                  onClick={() => setModal('shareOpen', true)}
                  title={t('topbar.share')}
                  className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-500"
                >
                  <Share2 className="w-4 h-4" />
                </button>
                <button
                  type="button"
                  onClick={() => setModal('importExportOpen', true)}
                  title={t('topbar.export')}
                  className="hidden sm:inline-flex p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-zinc-800 text-slate-500"
                >
                  <Archive className="w-4 h-4" />
                </button>

                <div className="h-4 w-px bg-slate-200 dark:bg-zinc-700 mx-0.5 sm:mx-1" />

                <button
                  type="button"
                  onClick={() => setRightPanel(rightPanel === 'toc' ? 'none' : 'toc')}
                  className={`inline-flex items-center gap-1 px-1.5 md:px-2 py-1 rounded-lg text-xs transition ${
                    rightPanel === 'toc'
                      ? 'bg-blue-50 dark:bg-blue-950/50 text-blue-600 dark:text-blue-300'
                      : 'text-slate-500 hover:bg-slate-100 dark:hover:bg-zinc-800'
                  }`}
                  title={t('topbar.tocTitle')}
                  aria-label={t('topbar.tocTitle')}
                >
                  <ListOrdered className="w-3.5 h-3.5" />
                  <span className="hidden md:inline">{t('topbar.toc')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => setRightPanel(rightPanel === 'backlinks' ? 'none' : 'backlinks')}
                  className={`inline-flex items-center gap-1 px-1.5 md:px-2 py-1 rounded-lg text-xs transition ${
                    rightPanel === 'backlinks'
                      ? 'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-600 dark:text-emerald-300'
                      : 'text-slate-500 hover:bg-slate-100 dark:hover:bg-zinc-800'
                  }`}
                  title={t('topbar.backlinksTitle')}
                  aria-label={t('topbar.backlinksTitle')}
                >
                  <Link2 className="w-3.5 h-3.5" />
                  <span className="hidden md:inline">{t('topbar.backlinks')}</span>
                </button>
              </>
            )}

            <button
              type="button"
              onClick={() => setRightPanel(rightPanel === 'ai' ? 'none' : 'ai')}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-xs font-medium transition ${
                rightPanel === 'ai'
                  ? 'bg-purple-600 text-white'
                  : 'bg-purple-50 dark:bg-purple-950/50 text-purple-700 dark:text-purple-300 hover:bg-purple-100'
              }`}
            >
              <Sparkles className="w-3.5 h-3.5" />
              <span className="hidden sm:inline">{t('topbar.aiAssistant')}</span>
            </button>
          </div>
        </header>

        {/* Optimistic Lock Conflict Banner */}
        {saveState === 'conflict' && activePage && !graphViewOpen && (
          <div
            role="alert"
            className="no-print shrink-0 px-4 py-2.5 border-b border-amber-300 dark:border-amber-800/70 bg-amber-50 dark:bg-amber-950/40 flex flex-wrap items-center justify-between gap-3 text-xs"
          >
            <div className="flex items-start gap-2 min-w-0">
              <AlertTriangle className="w-4 h-4 text-amber-600 dark:text-amber-400 shrink-0 mt-0.5" />
              <div className="space-y-0.5">
                <div className="font-semibold text-amber-900 dark:text-amber-200">
                  {t('conflict.bannerTitle')}
                </div>
                <div className="text-[11px] text-amber-800/90 dark:text-amber-300/90">
                  {t('conflict.bannerDesc')}
                  {conflictServerUpdatedAt && (
                    <span className="ml-2 font-mono">
                      {t('conflict.serverUpdatedAt', {
                        time: formatLocalDateTime(conflictServerUpdatedAt, true),
                      })}
                    </span>
                  )}
                </div>
              </div>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <button
                type="button"
                onClick={() => void handleReloadLatest()}
                className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg bg-white dark:bg-zinc-900 border border-amber-300 dark:border-amber-700 text-amber-900 dark:text-amber-200 hover:bg-amber-100/60 dark:hover:bg-amber-900/40 font-medium transition"
              >
                <RefreshCw className="w-3.5 h-3.5" />
                {t('conflict.reloadLatest')}
              </button>
              <button
                type="button"
                onClick={() => void flushPendingSave({ force: true })}
                className="px-3 py-1.5 rounded-lg bg-amber-600 hover:bg-amber-700 text-white font-medium transition"
              >
                {t('conflict.forceSave')}
              </button>
            </div>
          </div>
        )}

        {/* Main Body + Right Panel */}
        <div className="flex-1 min-h-0 flex">
          {graphViewOpen ? (
            <ErrorBoundary compact label={t('workspace.graphLabel')} resetKey="graph">
              <Suspense
                fallback={
                  <div className="flex-1 flex items-center justify-center text-xs text-slate-400">
                    {t('workspace.loadingGraph')}
                  </div>
                }
              >
                <GraphView
                  onNavigatePage={handleNavigatePage}
                  onClose={() => setModal('graphViewOpen', false)}
                />
              </Suspense>
            </ErrorBoundary>
          ) : pageLoadError && !activePage ? (
            <div className="flex-1 flex flex-col items-center justify-center p-8 text-center space-y-3">
              <AlertCircle className="w-8 h-8 text-rose-500" />
              <div className="text-sm font-semibold">{t('workspace.loadErrorTitle')}</div>
              <div className="text-xs text-slate-500 dark:text-zinc-400 max-w-md">{pageLoadError}</div>
              <div className="flex items-center gap-2 pt-1">
                {pageId && (
                  <button
                    type="button"
                    onClick={() => loadPageById(pageId)}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium"
                  >
                    <RefreshCw className="w-3.5 h-3.5" />
                    {t('workspace.retryLoad')}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => {
                    setPageLoadError(null);
                    navigate('/', { replace: true });
                  }}
                  className="px-4 py-2 rounded-xl border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800 text-xs font-medium"
                >
                  {t('workspace.backHome')}
                </button>
              </div>
            </div>
          ) : !activePage ? (
            <div className="flex-1 flex flex-col items-center justify-center p-8 text-center space-y-4">
              <div className="text-4xl">✨</div>
              <div className="text-base font-semibold">{t('workspace.emptyTitle')}</div>
              <button
                type="button"
                onClick={async () => {
                  try {
                    const p = await createPage();
                    handleNavigatePage(p.id);
                  } catch (err) {
                    toast.error(err instanceof Error ? err.message : t('workspace.errCreateDoc'));
                  }
                }}
                className="px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium"
              >
                {t('workspace.createFirstDoc')}
              </button>
            </div>
          ) : (
            <main className="flex-1 min-w-0 overflow-y-auto print-container">
              <div
                className={`mx-auto px-6 sm:px-14 py-8 sm:py-12 transition-all ${
                  activePage.is_full_width || activePage.is_database ? 'max-w-6xl' : 'max-w-3xl'
                }`}
              >
                {/* Page Header: Icon + Title + Tags */}
                <div className="space-y-3 mb-6">
                  <div ref={iconPickerRef} className="flex items-center gap-3 relative">
                    <button
                      type="button"
                      onClick={() => setIconPickerOpen((v) => !v)}
                      className="text-4xl hover:scale-110 transition select-none"
                      title={t('topbar.changeIcon')}
                    >
                      {activePage.icon || (activePage.is_database ? '🗃️' : '📄')}
                    </button>
                    {iconPickerOpen && (
                      <div className="no-print absolute left-0 top-12 z-30 rounded-xl border border-slate-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 shadow-xl p-2 flex flex-wrap gap-1 w-52">
                        {PAGE_ICONS.map((ic) => (
                          <button
                            key={ic}
                            type="button"
                            onClick={async () => {
                              const prevIcon = activePage.icon;
                              updateActivePageLocal({ icon: ic });
                              setIconPickerOpen(false);
                              try {
                                const updated = await api.updatePage(activePage.id, { icon: ic });
                                if (updated?.updated_at) {
                                  lastSyncedUpdatedAtRef.current = {
                                    pageId: activePage.id,
                                    updatedAt: updated.updated_at,
                                  };
                                  updateActivePageLocal({ updated_at: updated.updated_at });
                                }
                                await loadTree();
                              } catch (err) {
                                updateActivePageLocal({ icon: prevIcon });
                                toast.error(err instanceof Error ? err.message : t('workspace.errIcon'));
                              }
                            }}
                            className="p-1.5 rounded hover:bg-slate-100 dark:hover:bg-zinc-800 text-lg"
                          >
                            {ic}
                          </button>
                        ))}
                      </div>
                    )}

                    <input
                      value={titleDraft}
                      onChange={(e) => {
                        setTitleDraft(e.target.value);
                        updateActivePageLocal({ title: e.target.value });
                        scheduleUpdate({ title: e.target.value }, true);
                      }}
                      placeholder={t('common.untitled')}
                      className="flex-1 text-3xl sm:text-4xl font-bold bg-transparent outline-none"
                    />
                  </div>

                  {/* Tags bar */}
                  {!activePage.is_database && (
                    <div className="no-print flex flex-wrap items-center gap-1.5 text-xs">
                      <Tag className="w-3.5 h-3.5 text-slate-400" />
                      {(activePage.tags || []).map((tagItem) => (
                        <span
                          key={tagItem}
                          className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-slate-100 dark:bg-zinc-800 text-slate-600 dark:text-zinc-300"
                        >
                          #{tagItem}
                          <button
                            type="button"
                            onClick={() => {
                              const next = activePage.tags.filter((x) => x !== tagItem);
                              updateActivePageLocal({ tags: next });
                              scheduleUpdate({ tags: next });
                            }}
                            className="text-slate-400 hover:text-rose-500 ml-0.5"
                          >
                            ×
                          </button>
                        </span>
                      ))}
                      <input
                        value={newTag}
                        onChange={(e) => setNewTag(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229 && newTag.trim()) {
                            const tag = newTag.trim();
                            if (!activePage.tags.includes(tag)) {
                              const next = [...activePage.tags, tag];
                              updateActivePageLocal({ tags: next });
                              scheduleUpdate({ tags: next });
                            }
                            setNewTag('');
                          }
                        }}
                        placeholder={t('topbar.addTagPlaceholder')}
                        className="w-24 bg-transparent outline-none text-slate-500 placeholder:text-slate-300 dark:placeholder:text-zinc-600"
                      />
                    </div>
                  )}
                </div>

                {activePage.is_database ? (
                  activeDatabase ? (
                    <ErrorBoundary compact label={t('workspace.databaseLabel')} resetKey={activeDatabase.database.id}>
                      <Suspense
                        fallback={
                          <div className="py-12 text-center text-xs text-slate-400">
                            {t('workspace.loadingDatabase')}
                          </div>
                        }
                      >
                        <DatabaseContainer
                          databaseId={activeDatabase.database.id}
                          initialData={activeDatabase}
                          pageTitle={activePage.title}
                          pageIcon={activePage.icon}
                          onOpenPage={handleNavigatePage}
                        />
                      </Suspense>
                    </ErrorBoundary>
                  ) : (
                    <div className="py-12 text-center text-xs text-slate-400">{t('workspace.loadingDatabase')}</div>
                  )
                ) : (
                  <>
                    <AiSummaryCard
                      pageId={activePage.id}
                      initialSummary={activePage.summary}
                      triggerKey={summaryTrigger}
                      onSavedSummary={(sum) => updateActivePageLocal({ summary: sum })}
                      onInsertCallout={async (sumText) => {
                        const pending = pendingSaveRef.current;
                        const extraPatch =
                          pending && pending.pageId === activePage.id ? pending.patch : {};
                        const needSidebar =
                          pending && pending.pageId === activePage.id ? pending.refreshSidebar : false;
                        cancelPendingSave();
                        const cur = activePage.content_json;
                        const parsedNodes = markdownToTipTapNodes(sumText);
                        const nextDoc: TipTapJSON = {
                          type: 'doc',
                          content: [
                            {
                              type: 'callout',
                              attrs: { icon: '✨', color: 'purple' },
                              content: parsedNodes,
                            },
                            ...(cur.content || []),
                          ],
                        };
                        await api.updatePage(activePage.id, {
                          ...extraPatch,
                          content_json: nextDoc,
                        });
                        if (needSidebar) await loadTree();
                        await openPage(activePage.id);
                      }}
                    />

                    <ErrorBoundary compact label={t('workspace.editorLabel')} resetKey={`${activePage.id}-${editorRevision}`}>
                      <BlockEditor
                        key={`${activePage.id}-${editorRevision}`}
                        pageId={activePage.id}
                        initialContent={activePage.content_json}
                        editable
                        allPages={allPages}
                        promptTemplates={promptTemplates}
                        onChangeContent={(json) => {
                          updateActivePageLocal({ content_json: json });
                          scheduleUpdate({ content_json: json });
                        }}
                        onNavigatePage={handleNavigatePage}
                        onHeadingsChange={setActiveHeadings}
                        onTriggerSummarize={() => setSummaryTrigger((n) => n + 1)}
                        renderInlineDatabase={(dbId, ro) => (
                          <ErrorBoundary compact label={t('workspace.inlineDatabaseLabel')} resetKey={dbId}>
                            <Suspense
                              fallback={
                                <div className="py-6 text-center text-xs text-slate-400">
                                  {t('workspace.loadingDatabase')}
                                </div>
                              }
                            >
                              <DatabaseContainer databaseId={dbId} readonly={ro} onOpenPage={handleNavigatePage} />
                            </Suspense>
                          </ErrorBoundary>
                        )}
                      />
                    </ErrorBoundary>
                  </>
                )}
              </div>
            </main>
          )}

          {/* Right Slide-out Panels */}
          {rightPanel !== 'none' && (
            <>
              <div
                onClick={() => setRightPanel('none')}
                className="no-print md:hidden fixed inset-0 top-12 z-20 bg-black/30"
              />
              <div className="no-print fixed md:static right-0 inset-y-0 top-12 md:top-0 z-30 w-80 sm:w-96 shrink-0 h-[calc(100%-3rem)] md:h-full shadow-2xl md:shadow-none">
                {rightPanel === 'ai' && (
                  <ErrorBoundary compact label={t('topbar.aiAssistant')} resetKey="ai">
                    <Suspense
                      fallback={
                        <div className="h-full flex items-center justify-center bg-white dark:bg-[#202020] border-l border-slate-200 dark:border-zinc-800 text-xs text-slate-400">
                          {t('common.loading')}
                        </div>
                      }
                    >
                      <AiSidebar onClose={() => setRightPanel('none')} onNavigatePage={handleNavigatePage} />
                    </Suspense>
                  </ErrorBoundary>
                )}
                {rightPanel === 'toc' && <TocPanel onClose={() => setRightPanel('none')} />}
                {rightPanel === 'backlinks' && activePage && (
                  <BacklinksPanel
                    pageId={activePage.id}
                    onClose={() => setRightPanel('none')}
                    onNavigatePage={handleNavigatePage}
                  />
                )}
              </div>
            </>
          )}
        </div>
      </div>

      {/* Global Modals */}
      <CommandPalette
        open={commandPaletteOpen}
        onClose={() => setModal('commandPaletteOpen', false)}
        onNavigatePage={handleNavigatePage}
      />
      <Suspense fallback={null}>
        {activePage && versionsOpen && (
          <VersionHistoryModal
            open={versionsOpen}
            pageId={activePage.id}
            onClose={() => setModal('versionsOpen', false)}
            onRestored={refreshActivePage}
          />
        )}
        {activePage && shareOpen && (
          <ShareModal
            open={shareOpen}
            pageId={activePage.id}
            pageTitle={activePage.title}
            onClose={() => setModal('shareOpen', false)}
          />
        )}
        {templatesOpen && (
          <TemplatesModal
            open={templatesOpen}
            onClose={() => setModal('templatesOpen', false)}
            onNavigatePage={handleNavigatePage}
          />
        )}
        {clipperOpen && (
          <WebClipperModal
            open={clipperOpen}
            onClose={() => setModal('clipperOpen', false)}
            onNavigatePage={handleNavigatePage}
          />
        )}
        {importExportOpen && (
          <ImportExportModal
            open={importExportOpen}
            onClose={() => setModal('importExportOpen', false)}
            onNavigatePage={handleNavigatePage}
          />
        )}
        {trashOpen && (
          <TrashModal
            open={trashOpen}
            onClose={() => setModal('trashOpen', false)}
            onNavigatePage={handleNavigatePage}
          />
        )}
        {settingsOpen && (
          <SettingsModal open={settingsOpen} onClose={() => setModal('settingsOpen', false)} />
        )}
      </Suspense>
    </div>
  );
};

export const App: React.FC = () => {
  const { t } = useI18n();
  return (
    <ErrorBoundary>
      <BrowserRouter>
        <Suspense
          fallback={
            <div className="min-h-screen flex items-center justify-center text-sm text-slate-400">
              {t('common.loading')}
            </div>
          }
        >
          <Routes>
            <Route path="/share/:token" element={<PublicSharePage />} />
            <Route path="/p/:pageId" element={<WorkspaceView />} />
            <Route path="*" element={<WorkspaceView />} />
          </Routes>
        </Suspense>
      </BrowserRouter>
      <ToastContainer />
    </ErrorBoundary>
  );
};

export default App;
