#!/usr/bin/env node
/** Compare archived SSE evidence cards with the persisted DB result_json (read-only). */
import fs from 'node:fs';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..', '..');
const text = fs.readFileSync(path.join(root, 'qa/evidence/real-sse-search-1.txt'), 'utf8');
const frames = [];
let cur = null;
for (const line of text.split(/\r?\n/)) {
  if (line.startsWith('event: ')) {
    cur = { event: line.slice(7).trim(), data: '' };
    frames.push(cur);
  } else if (line.startsWith('data: ') && cur) {
    cur.data += line.slice(6);
  }
}
const ev = frames.find((f) => f.event === 'evidence');
const sseCards = JSON.parse(ev.data).cards;
const r = spawnSync('docker', ['exec', 'fanzhesou-mysql', 'mysql', '-ufanzhesou', '-pfanzhesou_local_pw',
  '-D', 'fanzhesou', '--default-character-set=utf8mb4', '-N', '-B', '-e',
  "SELECT result_json FROM decisions WHERE id='7ba43aca-0206-42ad-a2ee-a7da5a8ffdc9'"], { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
const dbCards = JSON.parse(r.stdout).evidence;
const len = (c) => [...String(c.content_text || '')].length;
console.log(JSON.stringify({
  sse_cards: sseCards.length,
  sse_max: Math.max(...sseCards.map(len)),
  sse_over1600: sseCards.map(len).filter((n) => n > 1600),
  db_cards: dbCards.length,
  db_max: Math.max(...dbCards.map(len)),
  db_over1600: dbCards.map(len).filter((n) => n > 1600),
  same_titles: sseCards.map((c) => c.title).join('|') === dbCards.map((c) => c.title).join('|'),
  sse_lengths: sseCards.map(len),
  db_lengths: dbCards.map(len),
}, null, 2));
