import React, { useEffect, useMemo, useState } from 'react';
import { Check } from 'lucide-react';
import { getLoadedKatex, loadKatex } from '@/lib/katexLoader';
import { isSafeHref, isSafeImageSrc, markdownToTipTapNodes } from '@/lib/markdown';
import type { Citation, TipTapJSON } from '@/types';

const LazyKatexBlock: React.FC<{ latex: string }> = ({ latex }) => {
  const [katexMod, setKatexMod] = useState(() => getLoadedKatex());

  useEffect(() => {
    if (katexMod) return;
    let active = true;
    void loadKatex().then((mod) => {
      if (active) setKatexMod(mod);
    });
    return () => {
      active = false;
    };
  }, [katexMod]);

  if (!katexMod) {
    return (
      <div className="rounded-lg border border-slate-200 dark:border-zinc-700 bg-slate-50/70 dark:bg-zinc-800/40 px-3 py-2 overflow-x-auto text-center">
        <span className="text-xs text-slate-400 font-mono">{latex}</span>
      </div>
    );
  }

  let html = '';
  let errMsg = '';
  try {
    html = katexMod.renderToString(latex || '', {
      displayMode: true,
      throwOnError: false,
      trust: false,
    });
  } catch (e) {
    errMsg = e instanceof Error ? e.message : 'LaTeX 渲染失败';
  }

  return (
    <div className="rounded-lg border border-slate-200 dark:border-zinc-700 bg-slate-50/70 dark:bg-zinc-800/40 px-3 py-2 overflow-x-auto text-center">
      {errMsg ? (
        <span className="text-xs text-rose-500">{errMsg}</span>
      ) : (
        <div dangerouslySetInnerHTML={{ __html: html }} />
      )}
    </div>
  );
};

interface MarkdownViewProps {
  content: string;
  size?: 'xs' | 'sm';
  citations?: Citation[];
  onNavigatePage?: (pageId: string) => void;
  className?: string;
}

export const MarkdownView: React.FC<MarkdownViewProps> = ({
  content,
  size = 'sm',
  citations,
  onNavigatePage,
  className = '',
}) => {
  const blocks = useMemo(() => markdownToTipTapNodes(content), [content]);

  const citationByIndex = useMemo(() => {
    const map = new Map<number, Citation>();
    if (citations) {
      for (const c of citations) {
        map.set(c.index, c);
      }
    }
    return map;
  }, [citations]);

  const isXs = size === 'xs';
  const textCls = isXs ? 'text-xs leading-relaxed' : 'text-sm leading-relaxed';

  const renderTextWithCitations = (text: string, keyPrefix: string): React.ReactNode => {
    if (citationByIndex.size === 0 || !onNavigatePage) return text;
    const parts = text.split(/(\[\d+\])/g);
    if (parts.length === 1) return text;
    return parts.map((part, idx) => {
      const m = /^\[(\d+)\]$/.exec(part);
      if (m) {
        const c = citationByIndex.get(Number(m[1]));
        if (c) {
          return (
            <button
              key={`${keyPrefix}-cit-${idx}`}
              type="button"
              onClick={() => onNavigatePage(c.page_id)}
              title={`${c.page_title}${c.heading_path ? ` · ${c.heading_path}` : ''}`}
              className="inline-flex items-center px-1 py-0 mx-0.5 rounded bg-blue-100 dark:bg-blue-950/70 text-blue-700 dark:text-blue-300 text-[10px] font-semibold hover:underline align-baseline"
            >
              [{c.index}]
            </button>
          );
        }
      }
      return <React.Fragment key={`${keyPrefix}-txt-${idx}`}>{part}</React.Fragment>;
    });
  };

  const renderInline = (nodes: TipTapJSON[] | undefined, keyPrefix: string): React.ReactNode => {
    if (!nodes || nodes.length === 0) return null;
    return nodes.map((node, idx) => {
      const key = `${keyPrefix}-${idx}`;
      if (node.type !== 'text') return null;
      const hasInteractiveOrCodeMark = (node.marks || []).some(
        (m) => m.type === 'code' || m.type === 'link',
      );
      let el: React.ReactNode = hasInteractiveOrCodeMark
        ? node.text || ''
        : renderTextWithCitations(node.text || '', key);

      for (const mark of node.marks || []) {
        switch (mark.type) {
          case 'code':
            el = (
              <code className="px-1 py-0.5 rounded bg-slate-200/75 dark:bg-zinc-800 text-rose-600 dark:text-rose-300 font-mono text-[0.9em]">
                {el}
              </code>
            );
            break;
          case 'bold':
            el = <strong className="font-semibold text-slate-900 dark:text-zinc-50">{el}</strong>;
            break;
          case 'italic':
            el = <em className="italic">{el}</em>;
            break;
          case 'strike':
            el = <del className="line-through opacity-70">{el}</del>;
            break;
          case 'link': {
            const href = typeof mark.attrs?.href === 'string' ? mark.attrs.href : '';
            if (href && isSafeHref(href)) {
              el = (
                <a
                  href={href}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-blue-600 dark:text-blue-400 underline hover:opacity-80"
                >
                  {el}
                </a>
              );
            }
            break;
          }
          default:
            break;
        }
      }

      return <React.Fragment key={key}>{el}</React.Fragment>;
    });
  };

  const renderBlock = (node: TipTapJSON, idx: number): React.ReactNode => {
    const key = `blk-${idx}`;
    switch (node.type) {
      case 'heading': {
        const lvl = Number(node.attrs?.level) || 2;
        const inner = renderInline(node.content, key);
        if (lvl === 1) {
          return (
            <h1 key={key} className={`${isXs ? 'text-sm' : 'text-base'} font-bold text-slate-900 dark:text-zinc-50 pt-1`}>
              {inner}
            </h1>
          );
        }
        if (lvl === 2) {
          return (
            <h2 key={key} className={`${isXs ? 'text-[13px]' : 'text-[15px]'} font-semibold text-slate-900 dark:text-zinc-50 pt-1`}>
              {inner}
            </h2>
          );
        }
        return (
          <h3 key={key} className={`${isXs ? 'text-xs' : 'text-sm'} font-semibold text-slate-800 dark:text-zinc-100 pt-0.5`}>
            {inner}
          </h3>
        );
      }

      case 'paragraph':
        return (
          <p key={key} className={textCls}>
            {renderInline(node.content, key)}
          </p>
        );

      case 'bulletList':
        return (
          <ul key={key} className={`list-disc pl-4 space-y-1 ${textCls}`}>
            {(node.content || []).map((li, liIdx) => (
              <li key={`${key}-li-${liIdx}`}>
                {(li.content || []).map((child, cIdx) => (
                  <React.Fragment key={`${key}-li-${liIdx}-${cIdx}`}>
                    {renderInline(child.content, `${key}-li-${liIdx}-${cIdx}`)}
                  </React.Fragment>
                ))}
              </li>
            ))}
          </ul>
        );

      case 'orderedList':
        return (
          <ol key={key} className={`list-decimal pl-4 space-y-1 ${textCls}`}>
            {(node.content || []).map((li, liIdx) => (
              <li key={`${key}-ol-${liIdx}`}>
                {(li.content || []).map((child, cIdx) => (
                  <React.Fragment key={`${key}-ol-${liIdx}-${cIdx}`}>
                    {renderInline(child.content, `${key}-ol-${liIdx}-${cIdx}`)}
                  </React.Fragment>
                ))}
              </li>
            ))}
          </ol>
        );

      case 'taskList':
        return (
          <ul key={key} className={`space-y-1 ${textCls}`}>
            {(node.content || []).map((ti, tiIdx) => {
              const checked = Boolean(ti.attrs?.checked);
              return (
                <li key={`${key}-ti-${tiIdx}`} className="flex items-start gap-2">
                  <span
                    className={`mt-1 w-3.5 h-3.5 rounded border flex items-center justify-center shrink-0 ${
                      checked
                        ? 'bg-indigo-600 border-indigo-600 text-white'
                        : 'border-slate-300 dark:border-zinc-600 bg-white dark:bg-zinc-900'
                    }`}
                  >
                    {checked && <Check className="w-2.5 h-2.5" />}
                  </span>
                  <span className={checked ? 'line-through opacity-65' : ''}>
                    {(ti.content || []).map((child, cIdx) => (
                      <React.Fragment key={`${key}-ti-${tiIdx}-${cIdx}`}>
                        {renderInline(child.content, `${key}-ti-${tiIdx}-${cIdx}`)}
                      </React.Fragment>
                    ))}
                  </span>
                </li>
              );
            })}
          </ul>
        );

      case 'blockquote':
        return (
          <blockquote
            key={key}
            className={`border-l-2 border-indigo-400/80 dark:border-indigo-500/70 pl-3 py-0.5 text-slate-600 dark:text-zinc-300 space-y-1 ${textCls}`}
          >
            {(node.content || []).map((child, cIdx) => (
              <p key={`${key}-q-${cIdx}`}>{renderInline(child.content, `${key}-q-${cIdx}`)}</p>
            ))}
          </blockquote>
        );

      case 'codeBlock': {
        const lang = typeof node.attrs?.language === 'string' ? node.attrs.language : '';
        const code = (node.content || []).map((c) => c.text || '').join('');
        return (
          <div key={key} className="rounded-lg overflow-hidden border border-slate-200 dark:border-zinc-700 bg-slate-900 text-slate-100">
            {lang && (
              <div className="px-2.5 py-1 text-[10px] text-slate-400 bg-slate-950/60 border-b border-slate-800 font-mono">
                {lang}
              </div>
            )}
            <pre className="p-2.5 text-[11px] font-mono overflow-x-auto leading-relaxed">
              <code>{code}</code>
            </pre>
          </div>
        );
      }

      case 'horizontalRule':
        return <hr key={key} className="border-slate-200 dark:border-zinc-700 my-1.5" />;

      case 'table':
        return (
          <div key={key} className="overflow-x-auto rounded-lg border border-slate-200 dark:border-zinc-700">
            <table className={`w-full border-collapse ${isXs ? 'text-[11px]' : 'text-xs'}`}>
              <tbody>
                {(node.content || []).map((row, rIdx) => (
                  <tr
                    key={`${key}-r-${rIdx}`}
                    className={
                      rIdx === 0
                        ? 'bg-slate-100/80 dark:bg-zinc-800/80 font-semibold'
                        : 'border-t border-slate-200 dark:border-zinc-700'
                    }
                  >
                    {(row.content || []).map((cell, cIdx) => {
                      const Tag = cell.type === 'tableHeader' ? 'th' : 'td';
                      return (
                        <Tag key={`${key}-r-${rIdx}-c-${cIdx}`} className="px-2.5 py-1.5 text-left">
                          {(cell.content || []).map((p, pIdx) => (
                            <React.Fragment key={`${key}-r-${rIdx}-c-${cIdx}-${pIdx}`}>
                              {renderInline(p.content, `${key}-r-${rIdx}-c-${cIdx}-${pIdx}`)}
                            </React.Fragment>
                          ))}
                        </Tag>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        );

      case 'mathBlock': {
        const latex = typeof node.attrs?.latex === 'string' ? node.attrs.latex : '';
        return <LazyKatexBlock key={key} latex={latex} />;
      }

      case 'image': {
        const src = typeof node.attrs?.src === 'string' ? node.attrs.src : '';
        const alt = typeof node.attrs?.alt === 'string' ? node.attrs.alt : '';
        if (!src || !isSafeImageSrc(src)) return null;
        return <img key={key} src={src} alt={alt} className="rounded-lg max-w-full my-1.5" />;
      }

      default:
        return null;
    }
  };

  return (
    <div className={`space-y-1.5 text-slate-700 dark:text-zinc-200 break-words ${className}`}>
      {blocks.map((b, idx) => renderBlock(b, idx))}
    </div>
  );
};
