// Stable numeric versions, SemVer pre-releases and Connect's packaged Sudoku builds.
// Never infer an ordering from opaque hashes or unsupported identifiers.
const clean = (v: string) => v.trim().replace(/^v(?=\d)/i, '');
export const sameVersion = (a: string, b: string) => clean(a) === clean(b);
export function displayVersion(v: string, id: string) {
  return id !== 'geo' && /^\d/.test(v) ? 'v' + v : v;
}
const numeric = (a: string, b: string) => {
  const x = a.split('.'), y = b.split('.');
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const d = BigInt(x[i] || '0') - BigInt(y[i] || '0');
    if (d) return d > 0n ? 1 : -1;
  }
  return 0;
};
export function compareVersion(id: string, a: string, b: string): number | undefined {
  if (sameVersion(a,b)) return 0;
  const parse = (v: string) => clean(v).match(/^(\d+(?:\.\d+)*)(?:-([0-9A-Za-z]+(?:[.-][0-9A-Za-z]+)*))?(?:\+([0-9A-Za-z]+(?:[.-][0-9A-Za-z]+)*))?$/);
  const x = parse(a), y = parse(b);
  if (!x || !y) return undefined;
  const core = numeric(x[1],y[1]); if (core) return core;
  // Sudoku's numeric package revision is not a SemVer prerelease.
  if (id === 'sudoku' && (!x[2] || /^\d+$/.test(x[2])) && (!y[2] || /^\d+$/.test(y[2]))) {
    const revision = numeric(x[2] || '0', y[2] || '0'); if (revision) return revision;
  } else {
    if (!x[2] !== !y[2]) return x[2] ? -1 : 1;
    const p = (x[2] || '').split('.'), q = (y[2] || '').split('.');
    for (let i=0;i<Math.max(p.length,q.length);i++) {
      if (p[i]===q[i]) continue;
      if (p[i]===undefined) return -1; if (q[i]===undefined) return 1;
      const pn=/^\d+$/.test(p[i]), qn=/^\d+$/.test(q[i]);
      if (pn && qn) return numeric(p[i],q[i]);
      if (pn !== qn) return pn ? -1 : 1;
      return p[i] < q[i] ? -1 : 1;
    }
  }
  if (id === 'sudoku') {
    const build = (s?:string) => s?.match(/^connect\.(\d+(?:\.\d+)*)$/)?.[1];
    const xb=build(x[3]), yb=build(y[3]);
    if (xb || yb) return numeric(xb || '0',yb || '0');
  }
  return 0;
}
