#!/usr/bin/env node
/** F6 read-only evidence probe: DB rows vs e2e summary + PNG metadata inventory. */
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..', '..');
const q = (sql) => {
  const r = spawnSync('docker', ['exec', 'fanzhesou-mysql', 'mysql', '-ufanzhesou', '-pfanzhesou_local_pw',
    '-D', 'fanzhesou', '--default-character-set=utf8mb4', '-N', '-B', '-e', sql], { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
  if (r.status !== 0) throw new Error(r.stderr);
  return r.stdout.trim();
};

const out = { db: {}, png: {} };
const decisionId = '7ba43aca-0206-42ad-a2ee-a7da5a8ffdc9';
const raw = q(`SELECT result_json FROM decisions WHERE id='${decisionId}'`);
const result = JSON.parse(raw);
const cards = result.evidence || [];
const lens = cards.map((c) => [...String(c.content_text || '')].length);
out.db.decision = {
  id: decisionId,
  status: q(`SELECT CONCAT(status,'|',free_charged,'|',outcome) FROM decisions WHERE id='${decisionId}'`),
  cards: cards.length,
  card_ns: cards.map((c) => c.n),
  unique_urls: new Set(cards.map((c) => c.url)).size,
  https_urls: cards.filter((c) => /^https:\/\//.test(c.url || '')).length,
  hosts: [...new Set(cards.map((c) => { try { return new URL(c.url).hostname; } catch { return 'invalid'; } }))],
  content_rune_min: Math.min(...lens),
  content_rune_max: Math.max(...lens),
  content_over_1600: lens.filter((n) => n > 1600),
  regret_points: (result.regret_points || []).length,
  regret_citations: (result.regret_points || []).map((p) => p.citations),
  dataset: result.dataset || null,
};
const msgs = q(`SELECT CONCAT(role,'|',round,'|',CHAR_LENGTH(content),'|',citations_json) FROM decision_messages WHERE decision_id='${decisionId}' ORDER BY created_at`).split('\n');
out.db.messages = msgs;
out.db.feedback = q(`SELECT CONCAT(topic,'|',verdict,'|',actual_exit_cost_cny,'|',source) FROM decision_feedback ORDER BY created_at`).split('\n');

function pngChunks(file) {
  const b = fs.readFileSync(file);
  if (b.slice(0, 8).toString('hex') !== '89504e470d0a1a0a') return ['NOT_PNG'];
  let off = 8; const texts = [];
  while (off + 8 <= b.length) {
    const len = b.readUInt32BE(off);
    const type = b.slice(off + 4, off + 8).toString('ascii');
    const data = b.slice(off + 8, off + 8 + len);
    if (type === 'tEXt' || type === 'iTXt' || type === 'zTXt') {
      const z = data.indexOf(0);
      texts.push(type + ':' + data.slice(0, z > 0 ? z : 24).toString('latin1'));
    }
    off += 12 + len;
    if (type === 'IEND') break;
  }
  return texts;
}
for (const dir of ['web/_evidence', 'qa/evidence']) {
  const abs = path.join(root, dir);
  if (!fs.existsSync(abs)) continue;
  for (const f of fs.readdirSync(abs)) {
    if (!f.toLowerCase().endsWith('.png')) continue;
    out.png[`${dir}/${f}`] = pngChunks(path.join(abs, f));
  }
}
console.log(JSON.stringify(out, null, 2));
