import { Node, mergeAttributes } from '@tiptap/core';

export const ColumnExtension = Node.create({
  name: 'column',
  content: 'block+',
  isolating: true,
  parseHTML() {
    return [{ tag: 'div[data-type="column"]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return [
      'div',
      mergeAttributes(HTMLAttributes, {
        'data-type': 'column',
        class: 'flex-1 min-w-0 rounded-lg border border-dashed border-slate-200/70 dark:border-zinc-700/60 p-2.5',
      }),
      0,
    ];
  },
});

export const ColumnsExtension = Node.create({
  name: 'columns',
  group: 'block',
  content: 'column{2,3}',
  isolating: true,
  parseHTML() {
    return [{ tag: 'div[data-type="columns"]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return [
      'div',
      mergeAttributes(HTMLAttributes, {
        'data-type': 'columns',
        class: 'my-3 grid grid-cols-1 md:grid-flow-col md:auto-cols-fr gap-3',
      }),
      0,
    ];
  },
});
