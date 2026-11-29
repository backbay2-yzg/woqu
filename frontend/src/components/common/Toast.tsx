import React from 'react';
import { AlertCircle, CheckCircle2, Info, X } from 'lucide-react';
import { useToastStore } from '@/stores/toastStore';

export const ToastContainer: React.FC = () => {
  const items = useToastStore((s) => s.items);
  const dismiss = useToastStore((s) => s.dismiss);

  if (items.length === 0) return null;

  return (
    <div
      aria-live="polite"
      className="no-print fixed bottom-4 right-4 z-[80] flex flex-col gap-2 max-w-sm w-[calc(100vw-2rem)] pointer-events-none"
    >
      {items.map((item) => (
        <div
          key={item.id}
          role="status"
          className={`pointer-events-auto flex items-start gap-2.5 px-3.5 py-2.5 rounded-xl border shadow-xl text-xs backdrop-blur ${
            item.kind === 'error'
              ? 'bg-rose-50/95 dark:bg-rose-950/90 border-rose-200 dark:border-rose-800 text-rose-800 dark:text-rose-100'
              : item.kind === 'success'
                ? 'bg-emerald-50/95 dark:bg-emerald-950/90 border-emerald-200 dark:border-emerald-800 text-emerald-800 dark:text-emerald-100'
                : 'bg-white/95 dark:bg-zinc-900/95 border-slate-200 dark:border-zinc-700 text-slate-800 dark:text-zinc-100'
          }`}
        >
          {item.kind === 'error' ? (
            <AlertCircle className="w-4 h-4 shrink-0 mt-0.5 text-rose-500" />
          ) : item.kind === 'success' ? (
            <CheckCircle2 className="w-4 h-4 shrink-0 mt-0.5 text-emerald-500" />
          ) : (
            <Info className="w-4 h-4 shrink-0 mt-0.5 text-blue-500" />
          )}
          <span className="flex-1 leading-relaxed break-words">{item.message}</span>
          <button
            type="button"
            aria-label="关闭通知"
            onClick={() => dismiss(item.id)}
            className="p-0.5 rounded hover:bg-black/5 dark:hover:bg-white/10 opacity-70 hover:opacity-100 shrink-0"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      ))}
    </div>
  );
};
