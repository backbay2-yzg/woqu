import React from 'react';
import { t } from '@/lib/i18n';

interface ErrorBoundaryProps {
  children: React.ReactNode;
  resetKey?: string | number;
  compact?: boolean;
  label?: string;
}

interface ErrorBoundaryState {
  error: Error | null;
}

export class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = { error: null };
  }

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo): void {
    console.error(`[ErrorBoundary${this.props.label ? `:${this.props.label}` : ''}]`, error, info.componentStack);
  }

  componentDidUpdate(prevProps: ErrorBoundaryProps): void {
    if (this.state.error && prevProps.resetKey !== this.props.resetKey) {
      this.setState({ error: null });
    }
  }

  render() {
    if (this.state.error) {
      if (this.props.compact) {
        return (
          <div className="my-4 rounded-xl border border-rose-200 dark:border-rose-900/60 bg-rose-50/60 dark:bg-rose-950/25 p-5 space-y-2.5 text-xs">
            <div className="font-semibold text-rose-600 dark:text-rose-400">
              {this.props.label
                ? t('error.moduleRenderFailed', { label: this.props.label })
                : t('error.moduleRenderGeneric')}
            </div>
            <pre className="text-[11px] whitespace-pre-wrap break-all bg-white dark:bg-zinc-900 p-2.5 rounded-lg border border-rose-100 dark:border-zinc-800 text-slate-700 dark:text-zinc-300">
              {this.state.error.message}
            </pre>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => this.setState({ error: null })}
                className="px-3 py-1.5 rounded-lg bg-blue-600 text-white font-medium hover:bg-blue-700"
              >
                {t('error.retryRender')}
              </button>
              <button
                type="button"
                onClick={() => window.location.reload()}
                className="px-3 py-1.5 rounded-lg border border-slate-200 dark:border-zinc-700 hover:bg-slate-100 dark:hover:bg-zinc-800"
              >
                {t('common.refresh')}
              </button>
            </div>
          </div>
        );
      }

      return (
        <div className="min-h-screen flex items-center justify-center p-6 bg-white dark:bg-[#191919] text-slate-800 dark:text-zinc-100">
          <div className="max-w-lg w-full rounded-2xl border border-rose-200 dark:border-rose-900/60 bg-rose-50/50 dark:bg-rose-950/20 p-6 space-y-3">
            <div className="text-base font-bold text-rose-600 dark:text-rose-400">
              {t('error.pageRenderFailed')}
            </div>
            <pre className="text-xs whitespace-pre-wrap break-all bg-white dark:bg-zinc-900 p-3 rounded-xl border border-rose-100 dark:border-zinc-800">
              {this.state.error.message}
            </pre>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => this.setState({ error: null })}
                className="px-4 py-2 rounded-xl border border-slate-200 dark:border-zinc-700 text-xs font-medium hover:bg-slate-100 dark:hover:bg-zinc-800"
              >
                {t('error.tryRecover')}
              </button>
              <button
                type="button"
                onClick={() => window.location.reload()}
                className="px-4 py-2 rounded-xl bg-blue-600 text-white text-xs font-medium hover:bg-blue-700"
              >
                {t('common.refresh')}
              </button>
            </div>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}
