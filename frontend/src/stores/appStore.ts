import { create } from 'zustand';
import { api, setUnauthorizedHandler } from '@/lib/api';
import { t } from '@/lib/i18n';
import type {
  AIPromptTemplate,
  AuthStatus,
  DatabaseFull,
  Page,
  PageTreeItem,
} from '@/types';

export type RightPanelMode = 'none' | 'ai' | 'toc' | 'backlinks';
export type ThemeMode = 'light' | 'dark' | 'system';
export type ResolvedTheme = 'light' | 'dark';

interface AppState {
  authStatus: AuthStatus | null;
  authLoading: boolean;
  theme: ThemeMode;
  resolvedTheme: ResolvedTheme;
  sidebarOpen: boolean;
  rightPanel: RightPanelMode;

  tree: PageTreeItem[];
  allPages: PageTreeItem[];
  activePage: Page | null;
  activeDatabase: DatabaseFull | null;
  editorRevision: number;
  relatedDatabases: Record<string, DatabaseFull>;
  promptTemplates: AIPromptTemplate[];
  activeHeadings: Array<{ id: string; text: string; level: number }>;

  // Modals
  commandPaletteOpen: boolean;
  settingsOpen: boolean;
  templatesOpen: boolean;
  clipperOpen: boolean;
  importExportOpen: boolean;
  trashOpen: boolean;
  versionsOpen: boolean;
  shareOpen: boolean;
  graphViewOpen: boolean;

  setTheme: (theme: ThemeMode) => void;
  toggleTheme: () => void;
  setSidebarOpen: (open: boolean) => void;
  setRightPanel: (mode: RightPanelMode) => void;
  setActiveHeadings: (headings: Array<{ id: string; text: string; level: number }>) => void;
  setModal: (
    modal:
      | 'commandPaletteOpen'
      | 'settingsOpen'
      | 'templatesOpen'
      | 'clipperOpen'
      | 'importExportOpen'
      | 'trashOpen'
      | 'versionsOpen'
      | 'shareOpen'
      | 'graphViewOpen',
    open: boolean,
  ) => void;

  checkAuth: () => Promise<AuthStatus>;
  setAuthStatus: (status: AuthStatus) => void;
  loadWorkspace: () => Promise<void>;
  loadTree: () => Promise<void>;
  loadPromptTemplates: () => Promise<void>;
  openPage: (pageId: string) => Promise<void>;
  clearActivePage: () => void;
  refreshActivePage: () => Promise<void>;
  loadDatabaseFull: (dbId: string) => Promise<DatabaseFull | null>;
  createPage: (opts?: { parent_id?: string | null; title?: string; icon?: string }) => Promise<Page>;
  createDatabasePage: (opts?: { parent_page_id?: string | null; title?: string }) => Promise<DatabaseFull>;
  updateActivePageLocal: (patch: Partial<Page>) => void;
  flushPendingSaveFn: (() => Promise<void>) | null;
  registerFlushPendingSave: (fn: (() => Promise<void>) | null) => void;
  flushPendingSave: () => Promise<void>;
}

function getSystemPrefersDark(): boolean {
  return (
    typeof window !== 'undefined' &&
    Boolean(window.matchMedia?.('(prefers-color-scheme: dark)').matches)
  );
}

function resolveTheme(mode: ThemeMode): ResolvedTheme {
  if (mode === 'system') {
    return getSystemPrefersDark() ? 'dark' : 'light';
  }
  return mode;
}

function applyThemeClass(resolved: ResolvedTheme) {
  if (typeof document !== 'undefined') {
    document.documentElement.classList.toggle('dark', resolved === 'dark');
  }
}

function getInitialThemeMode(): ThemeMode {
  const saved = typeof window !== 'undefined' ? window.localStorage.getItem('woqu-theme') : null;
  if (saved === 'dark' || saved === 'light' || saved === 'system') {
    return saved;
  }
  return 'system';
}

const initialThemeMode = getInitialThemeMode();
const initialResolvedTheme = resolveTheme(initialThemeMode);
applyThemeClass(initialResolvedTheme);

let openPageSeq = 0;

export const useAppStore = create<AppState>((set, get) => ({
  authStatus: null,
  authLoading: true,
  theme: initialThemeMode,
  resolvedTheme: initialResolvedTheme,
  sidebarOpen: typeof window !== 'undefined' ? window.innerWidth >= 768 : true,
  rightPanel: 'none',

  tree: [],
  allPages: [],
  activePage: null,
  activeDatabase: null,
  editorRevision: 0,
  relatedDatabases: {},
  promptTemplates: [],
  activeHeadings: [],

  commandPaletteOpen: false,
  settingsOpen: false,
  templatesOpen: false,
  clipperOpen: false,
  importExportOpen: false,
  trashOpen: false,
  versionsOpen: false,
  shareOpen: false,
  graphViewOpen: false,

  setTheme: (theme) => {
    const resolvedTheme = resolveTheme(theme);
    applyThemeClass(resolvedTheme);
    if (typeof window !== 'undefined') {
      window.localStorage.setItem('woqu-theme', theme);
    }
    set({ theme, resolvedTheme });
  },
  toggleTheme: () => {
    const next: ThemeMode = get().resolvedTheme === 'dark' ? 'light' : 'dark';
    get().setTheme(next);
  },
  setSidebarOpen: (sidebarOpen) => set({ sidebarOpen }),
  setRightPanel: (rightPanel) => set({ rightPanel }),
  setActiveHeadings: (activeHeadings) => set({ activeHeadings }),
  setModal: (modal, open) => set({ [modal]: open } as Partial<AppState>),

  checkAuth: async () => {
    set({ authLoading: true });
    try {
      const status = await api.authStatus();
      set({ authStatus: status, authLoading: false });
      return status;
    } catch {
      const fallback: AuthStatus = {
        initialized: false,
        authenticated: false,
        local_no_auth: false,
        workspace_name: '我趣文档',
        workspace_icon: '✨',
      };
      set({ authStatus: fallback, authLoading: false });
      return fallback;
    }
  },

  setAuthStatus: (authStatus) => set({ authStatus }),

  loadWorkspace: async () => {
    await Promise.all([get().loadTree(), get().loadPromptTemplates()]);
  },

  loadTree: async () => {
    const [tree, allPages] = await Promise.all([api.getPagesTree(), api.getAllPages()]);
    set({ tree, allPages });
  },

  loadPromptTemplates: async () => {
    try {
      const promptTemplates = await api.listPromptTemplates();
      set({ promptTemplates });
    } catch {
      // ignore
    }
  },

  openPage: async (pageId: string) => {
    const seq = ++openPageSeq;
    const page = await api.getPage(pageId);
    if (seq !== openPageSeq) return;
    set((st) => ({
      activePage: page,
      activeDatabase: null,
      graphViewOpen: false,
      editorRevision: st.editorRevision + 1,
    }));

    if (page.is_database) {
      try {
        const dbFull = await api.getDatabaseByPage(page.id);
        if (seq !== openPageSeq) return;
        set((st) => ({
          activeDatabase: dbFull,
          relatedDatabases: { ...st.relatedDatabases, [dbFull.database.id]: dbFull },
        }));
        // Preload related databases for rollup/relation labels
        for (const prop of dbFull.database.schema) {
          if (prop.type === 'relation' && prop.relation_database_id) {
            void get().loadDatabaseFull(prop.relation_database_id);
          }
        }
      } catch {
        // ignore
      }
    }
  },

  clearActivePage: () => set({ activePage: null, activeDatabase: null }),

  refreshActivePage: async () => {
    const active = get().activePage;
    await get().loadTree();
    if (active) {
      try {
        await get().openPage(active.id);
      } catch {
        set({ activePage: null, activeDatabase: null });
      }
    }
  },

  loadDatabaseFull: async (dbId: string) => {
    try {
      const full = await api.getDatabaseFull(dbId);
      set((st) => ({
        relatedDatabases: { ...st.relatedDatabases, [dbId]: full },
        activeDatabase: st.activeDatabase?.database.id === dbId ? full : st.activeDatabase,
      }));
      return full;
    } catch {
      return null;
    }
  },

  createPage: async (opts) => {
    const p = await api.createPage({
      parent_id: opts?.parent_id ?? null,
      title: opts?.title ?? t('common.untitled'),
      icon: opts?.icon ?? '📄',
    });
    await get().loadTree();
    return p;
  },

  createDatabasePage: async (opts) => {
    const full = await api.createDatabase({
      parent_page_id: opts?.parent_page_id ?? null,
      title: opts?.title ?? t('common.untitledDb'),
      icon: '🗃️',
      is_inline: false,
    });
    await get().loadTree();
    return full;
  },

  updateActivePageLocal: (patch) => {
    set((st) => ({
      activePage: st.activePage ? { ...st.activePage, ...patch } : null,
    }));
  },

  flushPendingSaveFn: null,
  registerFlushPendingSave: (fn) => set({ flushPendingSaveFn: fn }),
  flushPendingSave: async () => {
    const fn = get().flushPendingSaveFn;
    if (fn) await fn();
  },
}));

if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
  const mq = window.matchMedia('(prefers-color-scheme: dark)');
  const onSystemThemeChange = () => {
    const st = useAppStore.getState();
    if (st.theme === 'system') {
      const nextResolved: ResolvedTheme = mq.matches ? 'dark' : 'light';
      applyThemeClass(nextResolved);
      useAppStore.setState({ resolvedTheme: nextResolved });
    }
  };
  if (typeof mq.addEventListener === 'function') {
    mq.addEventListener('change', onSystemThemeChange);
  }
}

setUnauthorizedHandler(() => {
  const st = useAppStore.getState();
  if (st.authStatus?.authenticated) {
    useAppStore.setState({
      authStatus: { ...st.authStatus, authenticated: false },
      activePage: null,
      activeDatabase: null,
      commandPaletteOpen: false,
      settingsOpen: false,
      templatesOpen: false,
      clipperOpen: false,
      importExportOpen: false,
      trashOpen: false,
      versionsOpen: false,
      shareOpen: false,
      graphViewOpen: false,
    });
  }
});
