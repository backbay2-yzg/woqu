import React, { useEffect, useRef, useState } from 'react';
import { useI18n } from '@/lib/i18n';
import { useAppStore, type ResolvedTheme } from '@/stores/appStore';

let mermaidModulePromise: Promise<typeof import('mermaid').default> | null = null;
let mermaidInitializedTheme: string | null = null;

export async function getMermaid(theme: ResolvedTheme) {
  if (!mermaidModulePromise) {
    mermaidModulePromise = import('mermaid').then((m) => m.default);
  }
  const mermaid = await mermaidModulePromise;
  const targetTheme = theme === 'dark' ? 'dark' : 'neutral';
  if (mermaidInitializedTheme !== targetTheme) {
    mermaid.initialize({
      startOnLoad: false,
      theme: targetTheme,
      securityLevel: 'strict',
      suppressErrorRendering: true,
    });
    mermaidInitializedTheme = targetTheme;
  }
  return mermaid;
}

interface MermaidPreviewProps {
  codeText: string;
  editable: boolean;
  onRequestEdit: () => void;
}

export const MermaidPreview: React.FC<MermaidPreviewProps> = ({ codeText, editable, onRequestEdit }) => {
  const { t } = useI18n();
  const resolvedTheme = useAppStore((s) => s.resolvedTheme);
  const [mermaidSvg, setMermaidSvg] = useState<string>('');
  const [mermaidErr, setMermaidErr] = useState<string>('');
  const renderCountRef = useRef(0);
  const idBaseRef = useRef(`mmd-${Math.random().toString(36).slice(2, 9)}`);

  useEffect(() => {
    let active = true;
    const render = async () => {
      try {
        const mermaid = await getMermaid(resolvedTheme);
        if (!active) return;
        renderCountRef.current += 1;
        const renderId = `${idBaseRef.current}-${renderCountRef.current}`;
        const res = await mermaid.render(renderId, codeText || 'flowchart LR\nA-->B');
        if (active) {
          setMermaidSvg(res.svg);
          setMermaidErr('');
        }
      } catch (err) {
        if (active) {
          setMermaidErr(err instanceof Error ? err.message : t('node.code.mermaidError'));
        }
      }
    };
    const timer = window.setTimeout(render, 250);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [codeText, resolvedTheme]);

  return (
    <div
      className="p-4 bg-white dark:bg-zinc-900 text-slate-900 dark:text-slate-100 overflow-x-auto flex justify-center"
      contentEditable={false}
      onDoubleClick={() => editable && onRequestEdit()}
      title={editable ? t('node.code.mermaidDoubleClick') : undefined}
    >
      {mermaidErr ? (
        <div className="text-xs text-rose-500 font-mono">{mermaidErr}</div>
      ) : (
        <div dangerouslySetInnerHTML={{ __html: mermaidSvg }} />
      )}
    </div>
  );
};
