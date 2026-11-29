import type { Page, PropertySchema } from '@/types';
import { parseFormula, type ASTNode } from './parser';

export type FormulaValue = unknown;

export interface FormulaEvalResult {
  value: FormulaValue;
  error?: string;
  formatted: string;
}

export interface FormulaContext {
  row: Page;
  schema: PropertySchema[];
  allDatabases?: Record<string, { schema: PropertySchema[]; rows: Page[] }>;
  resolveRollup?: (prop: PropertySchema, visiting?: Set<string>) => unknown;
  visiting?: Set<string>;
}

class FormulaError extends Error {
  code: string;
  constructor(code: string) {
    super(code);
    this.code = code;
  }
}

function toNum(v: unknown): number {
  if (typeof v === 'number') return Number.isNaN(v) ? 0 : v;
  if (typeof v === 'boolean') return v ? 1 : 0;
  if (v === null || v === undefined || v === '') return 0;
  const n = Number(v);
  return Number.isNaN(n) ? 0 : n;
}

function toBool(v: unknown): boolean {
  if (Array.isArray(v)) return v.length > 0;
  return Boolean(v);
}

function toStr(v: unknown): string {
  if (v === null || v === undefined) return '';
  if (v instanceof Date) return formatISODate(v);
  if (Array.isArray(v)) return v.map(toStr).join(', ');
  return String(v);
}

function toDate(v: unknown): Date {
  if (v instanceof Date) return v;
  if (typeof v === 'number') return new Date(v);
  const str = toStr(v).trim();
  if (!str) return new Date(NaN);
  // Handle YYYY-MM-DD cleanly in local time without UTC day shift
  const isoDateOnly = /^(\d{4})-(\d{2})-(\d{2})$/.exec(str);
  if (isoDateOnly) {
    return new Date(Number(isoDateOnly[1]), Number(isoDateOnly[2]) - 1, Number(isoDateOnly[3]));
  }
  return new Date(str);
}

function formatISODate(d: Date): string {
  if (Number.isNaN(d.getTime())) return '';
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

function formatDatePattern(d: Date, pattern: string): string {
  if (Number.isNaN(d.getTime())) return '';
  const tokens: Record<string, string> = {
    YYYY: String(d.getFullYear()),
    MM: String(d.getMonth() + 1).padStart(2, '0'),
    M: String(d.getMonth() + 1),
    DD: String(d.getDate()).padStart(2, '0'),
    D: String(d.getDate()),
    HH: String(d.getHours()).padStart(2, '0'),
    mm: String(d.getMinutes()).padStart(2, '0'),
    ss: String(d.getSeconds()).padStart(2, '0'),
  };
  return pattern.replace(/YYYY|MM|M|DD|D|HH|mm|ss/g, (tok) => tokens[tok] ?? tok);
}

function isEmptyVal(v: unknown): boolean {
  if (v === null || v === undefined || v === '') return true;
  if (Array.isArray(v)) return v.length === 0;
  if (v instanceof Date) return Number.isNaN(v.getTime());
  return false;
}

export function formatFormulaValue(v: unknown): string {
  if (v === null || v === undefined) return '';
  if (typeof v === 'boolean') return v ? 'true' : 'false';
  if (v instanceof Date) return formatISODate(v);
  if (Array.isArray(v)) return v.map(formatFormulaValue).join(', ');
  if (typeof v === 'number') {
    if (!Number.isFinite(v)) return '#ERR';
    return Number.isInteger(v) ? String(v) : String(Number(v.toFixed(6)));
  }
  return String(v);
}

function compareOrdered(l: unknown, r: unknown, op: '>' | '>=' | '<' | '<='): boolean {
  if (l instanceof Date || r instanceof Date) {
    const t1 = toDate(l).getTime();
    const t2 = toDate(r).getTime();
    if (Number.isNaN(t1) || Number.isNaN(t2)) return false;
    switch (op) {
      case '>':
        return t1 > t2;
      case '>=':
        return t1 >= t2;
      case '<':
        return t1 < t2;
      case '<=':
        return t1 <= t2;
    }
  }
  if (typeof l === 'string' && typeof r === 'string') {
    switch (op) {
      case '>':
        return l > r;
      case '>=':
        return l >= r;
      case '<':
        return l < r;
      case '<=':
        return l <= r;
    }
  }
  const n1 = toNum(l);
  const n2 = toNum(r);
  switch (op) {
    case '>':
      return n1 > n2;
    case '>=':
      return n1 >= n2;
    case '<':
      return n1 < n2;
    case '<=':
      return n1 <= n2;
  }
}

function equalsVal(l: unknown, r: unknown): boolean {
  if (l instanceof Date && r instanceof Date) {
    const t1 = l.getTime();
    const t2 = r.getTime();
    if (Number.isNaN(t1) && Number.isNaN(t2)) return true;
    return t1 === t2;
  }
  return l === r || toStr(l) === toStr(r);
}

function resolvePropValue(propKey: string, ctx: FormulaContext): unknown {
  const prop = ctx.schema.find((p) => p.name === propKey || p.id === propKey);
  if (!prop) {
    if (propKey === 'title' || propKey === '名称') return ctx.row.title;
    if (propKey === 'created_at') return ctx.row.created_at;
    if (propKey === 'updated_at') return ctx.row.updated_at;
    return undefined;
  }

  if (prop.type === 'title') {
    return (ctx.row.properties[prop.id] as string) || ctx.row.title;
  }
  if (prop.type === 'created_time') return ctx.row.created_at;
  if (prop.type === 'updated_time') return ctx.row.updated_at;

  if (prop.type === 'rollup' && ctx.resolveRollup) {
    const visiting = ctx.visiting ?? new Set<string>();
    const visitKey = `rollup:${ctx.row.id}:${prop.id}`;
    if (visiting.has(visitKey)) {
      throw new FormulaError('#CYCLE!');
    }
    visiting.add(visitKey);
    try {
      const val = ctx.resolveRollup(prop, visiting);
      if (val === '#CYCLE!') throw new FormulaError('#CYCLE!');
      return val;
    } finally {
      visiting.delete(visitKey);
    }
  }

  if (prop.type === 'formula') {
    const visiting = ctx.visiting ?? new Set<string>();
    const visitKey = `formula:${ctx.row.id}:${prop.id}`;
    if (visiting.has(visitKey) || visiting.has(prop.id)) {
      throw new FormulaError('#CYCLE!');
    }
    visiting.add(visitKey);
    try {
      const res = evaluateFormula(prop.formula_expression || '', { ...ctx, visiting });
      if (res.error) throw new FormulaError(res.error);
      return res.value;
    } finally {
      visiting.delete(visitKey);
    }
  }

  return ctx.row.properties[prop.id];
}

function evalNode(node: ASTNode, ctx: FormulaContext): FormulaValue {
  switch (node.kind) {
    case 'Literal':
      return node.value;

    case 'Ident': {
      if (node.name === 'pi' || node.name === 'PI') return Math.PI;
      if (node.name === 'e' || node.name === 'E') return Math.E;
      if (node.name === 'null') return null;
      if (node.name === 'undefined') return undefined;
      return resolvePropValue(node.name, ctx);
    }

    case 'Unary': {
      const val = evalNode(node.arg, ctx);
      if (node.op === '!') return !toBool(val);
      if (node.op === '-') return -toNum(val);
      if (node.op === '+') return +toNum(val);
      return val;
    }

    case 'Binary': {
      if (node.op === '&&') {
        const l = evalNode(node.left, ctx);
        return toBool(l) ? toBool(evalNode(node.right, ctx)) : false;
      }
      if (node.op === '||') {
        const l = evalNode(node.left, ctx);
        return toBool(l) ? true : toBool(evalNode(node.right, ctx));
      }

      const l = evalNode(node.left, ctx);
      const r = evalNode(node.right, ctx);

      switch (node.op) {
        case '+':
          if (typeof l === 'string' || typeof r === 'string') {
            return toStr(l) + toStr(r);
          }
          return toNum(l) + toNum(r);
        case '-':
          return toNum(l) - toNum(r);
        case '*':
          return toNum(l) * toNum(r);
        case '/': {
          const denom = toNum(r);
          if (denom === 0) throw new FormulaError('#DIV/0!');
          return toNum(l) / denom;
        }
        case '%': {
          const denom = toNum(r);
          if (denom === 0) throw new FormulaError('#DIV/0!');
          return toNum(l) % denom;
        }
        case '==':
          return equalsVal(l, r);
        case '!=':
          return !equalsVal(l, r);
        case '>':
          return compareOrdered(l, r, '>');
        case '>=':
          return compareOrdered(l, r, '>=');
        case '<':
          return compareOrdered(l, r, '<');
        case '<=':
          return compareOrdered(l, r, '<=');
      }
      return null;
    }

    case 'Ternary': {
      const c = evalNode(node.cond, ctx);
      return toBool(c) ? evalNode(node.thenBranch, ctx) : evalNode(node.elseBranch, ctx);
    }

    case 'Call':
      return evalCall(node.callee, node.args, ctx);
  }
}

function evalCall(name: string, args: ASTNode[], ctx: FormulaContext): FormulaValue {
  const fn = name.trim();

  // Short-circuiting functions
  if (fn === 'if') {
    const cond = args[0] ? toBool(evalNode(args[0], ctx)) : false;
    return cond ? (args[1] ? evalNode(args[1], ctx) : true) : args[2] ? evalNode(args[2], ctx) : false;
  }
  if (fn === 'ifs') {
    for (let i = 0; i + 1 < args.length; i += 2) {
      if (toBool(evalNode(args[i], ctx))) {
        return evalNode(args[i + 1], ctx);
      }
    }
    if (args.length % 2 === 1) {
      return evalNode(args[args.length - 1], ctx);
    }
    return '';
  }
  if (fn === 'and') {
    return args.every((a) => toBool(evalNode(a, ctx)));
  }
  if (fn === 'or') {
    return args.some((a) => toBool(evalNode(a, ctx)));
  }

  const vals = args.map((a) => evalNode(a, ctx));

  switch (fn) {
    case 'prop':
      return resolvePropValue(toStr(vals[0]), ctx);
    case 'not':
      return !toBool(vals[0]);
    case 'empty':
      return isEmptyVal(vals[0]);
    case 'coalesce':
      for (const v of vals) {
        if (!isEmptyVal(v)) return v;
      }
      return '';

    // String functions
    case 'concat':
      return vals.map(toStr).join('');
    case 'join': {
      const sep = toStr(vals[0]);
      if (Array.isArray(vals[1])) return vals[1].map(toStr).join(sep);
      return vals.slice(1).map(toStr).join(sep);
    }
    case 'contains':
      if (Array.isArray(vals[0])) return vals[0].map(toStr).includes(toStr(vals[1]));
      return toStr(vals[0]).includes(toStr(vals[1]));
    case 'length':
      if (Array.isArray(vals[0])) return vals[0].length;
      return toStr(vals[0]).length;
    case 'slice':
    case 'substring': {
      const s = toStr(vals[0]);
      const start = toNum(vals[1]);
      const end = vals.length > 2 ? toNum(vals[2]) : undefined;
      return Array.isArray(vals[0]) ? vals[0].slice(start, end) : s.slice(start, end);
    }
    case 'lower':
      return toStr(vals[0]).toLowerCase();
    case 'upper':
      return toStr(vals[0]).toUpperCase();
    case 'trim':
      return toStr(vals[0]).trim();
    case 'replace': {
      let re: RegExp;
      try {
        re = new RegExp(toStr(vals[1]));
      } catch {
        throw new FormulaError('#ERR: 无效正则表达式');
      }
      return toStr(vals[0]).replace(re, toStr(vals[2]));
    }
    case 'replaceAll':
      return toStr(vals[0]).split(toStr(vals[1])).join(toStr(vals[2]));
    case 'split':
      return toStr(vals[0]).split(toStr(vals[1]));
    case 'test': {
      let re: RegExp;
      try {
        re = new RegExp(toStr(vals[1]));
      } catch {
        throw new FormulaError('#ERR: 无效正则表达式');
      }
      return re.test(toStr(vals[0]));
    }
    case 'format':
      return formatFormulaValue(vals[0]);

    // Number functions
    case 'round': {
      const n = toNum(vals[0]);
      const digits = Math.max(-20, Math.min(20, vals.length > 1 ? Math.trunc(toNum(vals[1])) : 0));
      const factor = Math.pow(10, digits);
      const res = Math.round(n * factor) / factor;
      if (!Number.isFinite(res)) throw new FormulaError('#ERR: 数值超出范围');
      return res;
    }
    case 'floor':
      return Math.floor(toNum(vals[0]));
    case 'ceil':
      return Math.ceil(toNum(vals[0]));
    case 'abs':
      return Math.abs(toNum(vals[0]));
    case 'sqrt': {
      const n = toNum(vals[0]);
      if (n < 0) throw new FormulaError('#ERR: 负数不能开平方');
      return Math.sqrt(n);
    }
    case 'pow': {
      const res = Math.pow(toNum(vals[0]), toNum(vals[1]));
      if (!Number.isFinite(res)) throw new FormulaError('#ERR: 数值无效或溢出');
      return res;
    }
    case 'mod': {
      const d = toNum(vals[1]);
      if (d === 0) throw new FormulaError('#DIV/0!');
      return toNum(vals[0]) % d;
    }
    case 'min': {
      const nums = flattenValues(vals).map(toNum);
      return nums.length ? Math.min(...nums) : 0;
    }
    case 'max': {
      const nums = flattenValues(vals).map(toNum);
      return nums.length ? Math.max(...nums) : 0;
    }
    case 'sum': {
      const nums = flattenValues(vals).map(toNum);
      return nums.reduce((a, b) => a + b, 0);
    }
    case 'avg': {
      const nums = flattenValues(vals).map(toNum);
      return nums.length ? nums.reduce((a, b) => a + b, 0) / nums.length : 0;
    }
    case 'toNumber':
      return toNum(vals[0]);

    // Date functions
    case 'now':
      return new Date();
    case 'today': {
      const d = new Date();
      return new Date(d.getFullYear(), d.getMonth(), d.getDate());
    }
    case 'parseDate':
      return toDate(vals[0]);
    case 'timestamp': {
      const d = toDate(vals[0]);
      return Number.isNaN(d.getTime()) ? 0 : d.getTime();
    }
    case 'year': {
      const d = toDate(vals[0]);
      return Number.isNaN(d.getTime()) ? null : d.getFullYear();
    }
    case 'month': {
      const d = toDate(vals[0]);
      return Number.isNaN(d.getTime()) ? null : d.getMonth() + 1;
    }
    case 'date': {
      const d = toDate(vals[0]);
      return Number.isNaN(d.getTime()) ? null : d.getDate();
    }
    case 'day': {
      const d = toDate(vals[0]);
      return Number.isNaN(d.getTime()) ? null : d.getDay();
    }
    case 'formatDate': {
      const d = toDate(vals[0]);
      const pat = toStr(vals[1]) || 'YYYY-MM-DD';
      return formatDatePattern(d, pat);
    }
    case 'dateAdd':
      return shiftDate(toDate(vals[0]), toNum(vals[1]), toStr(vals[2]));
    case 'dateSubtract':
      return shiftDate(toDate(vals[0]), -toNum(vals[1]), toStr(vals[2]));
    case 'dateBetween': {
      const d1 = toDate(vals[0]);
      const d2 = toDate(vals[1]);
      if (Number.isNaN(d1.getTime()) || Number.isNaN(d2.getTime())) return 0;
      const unit = normalizeDateUnit(toStr(vals[2]) || 'days');
      const diffMs = d1.getTime() - d2.getTime();
      const dstFix = (d2.getTimezoneOffset() - d1.getTimezoneOffset()) * 60000;
      switch (unit) {
        case 'years':
          return d1.getFullYear() - d2.getFullYear();
        case 'months':
          return (d1.getFullYear() - d2.getFullYear()) * 12 + (d1.getMonth() - d2.getMonth());
        case 'weeks':
          return Math.trunc((diffMs + dstFix) / (7 * 86400 * 1000));
        case 'hours':
          return Math.trunc(diffMs / (3600 * 1000));
        case 'minutes':
          return Math.trunc(diffMs / (60 * 1000));
        case 'seconds':
          return Math.trunc(diffMs / 1000);
        default:
          return Math.trunc((diffMs + dstFix) / 86400000);
      }
    }

    // List functions
    case 'count':
      if (vals.length === 0) return 0;
      if (vals.length > 1) return vals.filter((v) => !isEmptyVal(v)).length;
      return Array.isArray(vals[0]) ? vals[0].length : isEmptyVal(vals[0]) ? 0 : 1;
    case 'unique': {
      if (vals.length === 0) return [];
      if (vals.length > 1) return Array.from(new Set(vals));
      if (Array.isArray(vals[0])) return Array.from(new Set(vals[0]));
      return isEmptyVal(vals[0]) ? [] : [vals[0]];
    }
    case 'flat':
      return flattenValues(vals);
    case 'first':
      return Array.isArray(vals[0]) ? vals[0][0] : vals[0];
    case 'last':
      return Array.isArray(vals[0]) ? vals[0][vals[0].length - 1] : vals[0];
    case 'includes':
      return Array.isArray(vals[0]) ? vals[0].includes(vals[1]) : toStr(vals[0]).includes(toStr(vals[1]));

    default:
      throw new FormulaError(`#ERR: 未知函数 ${fn}`);
  }
}

function normalizeDateUnit(unit: string): string {
  const u = unit.trim().toLowerCase();
  if (u === 'year' || u === 'years') return 'years';
  if (u === 'month' || u === 'months') return 'months';
  if (u === 'week' || u === 'weeks') return 'weeks';
  if (u === 'hour' || u === 'hours') return 'hours';
  if (u === 'minute' || u === 'minutes') return 'minutes';
  if (u === 'second' || u === 'seconds') return 'seconds';
  return 'days';
}

function flattenValues(vals: unknown[]): unknown[] {
  const out: unknown[] = [];
  for (const v of vals) {
    if (Array.isArray(v)) out.push(...flattenValues(v));
    else if (v !== undefined && v !== null && v !== '') out.push(v);
  }
  return out;
}

function shiftDate(base: Date, amount: number, unit: string): Date {
  const d = new Date(base.getTime());
  if (Number.isNaN(d.getTime())) return d;
  switch (normalizeDateUnit(unit)) {
    case 'years':
      d.setFullYear(d.getFullYear() + amount);
      break;
    case 'months':
      d.setMonth(d.getMonth() + amount);
      break;
    case 'weeks':
      d.setDate(d.getDate() + amount * 7);
      break;
    case 'hours':
      d.setHours(d.getHours() + amount);
      break;
    case 'minutes':
      d.setMinutes(d.getMinutes() + amount);
      break;
    case 'seconds':
      d.setSeconds(d.getSeconds() + amount);
      break;
    default:
      d.setDate(d.getDate() + amount);
  }
  return d;
}

export function evaluateFormula(expression: string, ctx: FormulaContext): FormulaEvalResult {
  if (!expression || !expression.trim()) {
    return { value: '', formatted: '' };
  }
  try {
    const ast = parseFormula(expression);
    const val = evalNode(ast, ctx);
    return {
      value: val,
      formatted: formatFormulaValue(val),
    };
  } catch (err) {
    if (err instanceof FormulaError) {
      return { value: err.code, error: err.code, formatted: err.code };
    }
    const msg = err instanceof Error ? `#ERR: ${err.message}` : '#ERR';
    return { value: msg, error: msg, formatted: msg };
  }
}

export const FORMULA_FUNCTION_DOCS = [
  { name: 'prop("字段名")', desc: '读取当前行指定字段的值' },
  { name: 'if(条件, 真值, 假值)', desc: '条件分支判断' },
  { name: 'ifs(条件1, 值1, 条件2, 值2, ...)', desc: '多条件顺序判断' },
  { name: 'empty(值) / coalesce(a, b)', desc: '判空或取首个非空值' },
  { name: 'concat(a, b, ...) / join(分隔符, 列表)', desc: '字符串拼接' },
  { name: 'contains(文本, 子串) / replace(文本, 正则, 替换)', desc: '文本匹配与替换' },
  { name: 'round(数字, 位数) / sum(...) / avg(...)', desc: '数学与统计函数' },
  { name: 'today() / now() / dateBetween(日期1, 日期2, "days")', desc: '日期差与当前时间' },
  { name: 'dateAdd(日期, 数量, "days") / formatDate(日期, "YYYY-MM-DD")', desc: '日期加减与格式化' },
];
