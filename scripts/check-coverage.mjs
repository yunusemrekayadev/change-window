import { readFile } from 'node:fs/promises';

const report = await readFile('TestResults/coverage.out', 'utf8');
let covered = 0;
let total = 0;
for (const line of report.split(/\r?\n/)) {
  const match = line.match(/\/internal\/schedule\/\S+\.go:\S+ (\d+) (\d+)$/);
  if (!match) continue;
  const statements = Number(match[1]);
  total += statements;
  if (Number(match[2]) > 0) covered += statements;
}
if (!total) throw new Error('The Go coverage profile contains no scheduling package statements.');
const ratio = covered / total;
console.log('Scheduling package statement coverage: ' + (ratio * 100).toFixed(1) + '%');
if (ratio < 0.65) process.exitCode = 1;
