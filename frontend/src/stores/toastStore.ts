import { create } from 'zustand';

export type ToastKind = 'success' | 'error' | 'info';

export interface ToastItem {
  id: string;
  kind: ToastKind;
  message: string;
}

interface ToastState {
  items: ToastItem[];
  push: (kind: ToastKind, message: string, durationMs?: number) => void;
  dismiss: (id: string) => void;
}

const timers = new Map<string, number>();

export const useToastStore = create<ToastState>((set) => ({
  items: [],
  push: (kind, message, durationMs = 3500) => {
    const id = `toast_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`;
    set((st) => ({ items: [...st.items.slice(-4), { id, kind, message }] }));
    if (typeof window !== 'undefined' && durationMs > 0) {
      const t = window.setTimeout(() => {
        timers.delete(id);
        set((st) => ({ items: st.items.filter((i) => i.id !== id) }));
      }, durationMs);
      timers.set(id, t);
    }
  },
  dismiss: (id) => {
    const t = timers.get(id);
    if (t !== undefined) {
      window.clearTimeout(t);
      timers.delete(id);
    }
    set((st) => ({ items: st.items.filter((i) => i.id !== id) }));
  },
}));

export const toast = {
  success: (msg: string, durationMs?: number) => useToastStore.getState().push('success', msg, durationMs),
  error: (msg: string, durationMs = 5000) => useToastStore.getState().push('error', msg, durationMs),
  info: (msg: string, durationMs?: number) => useToastStore.getState().push('info', msg, durationMs),
};
