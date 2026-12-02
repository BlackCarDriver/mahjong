// ⚠️ 已弃用：web/public/tiles/ 现在使用一套外部矢量牌面（2026-11-30 导入），
// 本脚本生成的是最早的占位牌面，运行会覆盖正式牌面，除非确实要退回占位图否则不要执行。
//
// 生成 34 种麻将牌 + 牌背的 SVG，输出到 web/public/tiles/。
// 纯手写图形，不依赖外部字体或图片，构建后即可离线使用。
import { mkdirSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const outDir = resolve(here, '../public/tiles')
mkdirSync(outDir, { recursive: true })

const W = 60
const H = 84
const WAN = '#1f4e79'
const TIAO = '#1c7c4a'
const TONG = '#1f4e79'
const TONG_RED = '#c0392b'
const HONOR = '#22314a'

const numerals = ['一', '二', '三', '四', '五', '六', '七', '八', '九']
const honors = ['東', '南', '西', '北', '中', '發', '白']

// 点位：把 n 个图案均匀铺在牌面可用区域内。
function spots(n, area = { x: 10, y: 12, w: 40, h: 60 }) {
  const grid = {
    1: [[0.5, 0.5]],
    2: [[0.5, 0.28], [0.5, 0.72]],
    3: [[0.5, 0.2], [0.5, 0.5], [0.5, 0.8]],
    4: [[0.3, 0.28], [0.7, 0.28], [0.3, 0.72], [0.7, 0.72]],
    5: [[0.28, 0.24], [0.72, 0.24], [0.5, 0.5], [0.28, 0.76], [0.72, 0.76]],
    6: [[0.3, 0.2], [0.7, 0.2], [0.3, 0.5], [0.7, 0.5], [0.3, 0.8], [0.7, 0.8]],
    7: [[0.3, 0.16], [0.7, 0.16], [0.3, 0.4], [0.7, 0.4], [0.3, 0.64], [0.7, 0.64], [0.5, 0.87]],
    8: [[0.3, 0.14], [0.7, 0.14], [0.3, 0.38], [0.7, 0.38], [0.3, 0.62], [0.7, 0.62], [0.3, 0.86], [0.7, 0.86]],
    9: [[0.22, 0.2], [0.5, 0.2], [0.78, 0.2], [0.22, 0.5], [0.5, 0.5], [0.78, 0.5], [0.22, 0.8], [0.5, 0.8], [0.78, 0.8]],
  }[n] || [[0.5, 0.5]]
  return grid.map(([px, py]) => ({ x: area.x + px * area.w, y: area.y + py * area.h }))
}

function face(inner) {
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}">
  <defs>
    <linearGradient id="f" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" stop-color="#fffdf6"/>
      <stop offset="1" stop-color="#f2ecd8"/>
    </linearGradient>
  </defs>
  <rect x="1.5" y="1.5" width="${W - 3}" height="${H - 3}" rx="5" fill="url(#f)" stroke="#d8cca8" stroke-width="1.2"/>
  <rect x="4.5" y="4.5" width="${W - 9}" height="${H - 9}" rx="3" fill="none" stroke="#eee4c8" stroke-width="0.8"/>
  ${inner}
</svg>`
}

function dot(cx, cy, r, color, ringed) {
  if (!ringed) return `<circle cx="${cx}" cy="${cy}" r="${r}" fill="${color}"/>`
  return `<circle cx="${cx}" cy="${cy}" r="${r}" fill="none" stroke="${color}" stroke-width="2.6"/>
  <circle cx="${cx}" cy="${cy}" r="${r * 0.42}" fill="${color}"/>`
}

function stick(cx, cy, len) {
  const w = Math.max(2.2, len * 0.24)
  return `<rect x="${cx - w / 2}" y="${cy - len / 2}" width="${w}" height="${len}" rx="${w / 2}" fill="${TIAO}"/>
  <rect x="${cx - w / 2}" y="${cy - len / 2}" width="${w}" height="${len / 3}" rx="${w / 2}" fill="#2f9d63" opacity="0.85"/>`
}

function wanTile(n) {
  const num = numerals[n - 1]
  return face(`<text x="${W / 2}" y="42" text-anchor="middle" font-family="Songti SC, STSong, serif" font-size="30" fill="${WAN}">${num}</text>
  <text x="${W / 2}" y="68" text-anchor="middle" font-family="Songti SC, STSong, serif" font-size="22" fill="${WAN}">萬</text>`)
}

function tiaoTile(n) {
  const len = n === 1 ? 34 : n <= 3 ? 15 : 12
  const shapes = spots(n)
    .map((p) => stick(p.x, n === 1 ? p.y + 7 : p.y, len))
    .join('')
  const head = n === 1
    ? `<circle cx="${W / 2}" cy="16" r="3.4" fill="${TONG_RED}"/>`
    : ''
  return face(shapes + head)
}

function tongTile(n) {
  const r = n === 1 ? 17 : n <= 4 ? 8 : n <= 6 ? 7.2 : 6
  const ringed = n === 1
  const shapes = spots(n)
    .map((p, i) => dot(p.x, p.y, r, i % 2 === 0 ? TONG : TONG_RED, ringed))
    .join('')
  return face(shapes)
}

function honorTile(i) {
  const text = honors[i]
  const color = text === '中' ? TONG_RED : text === '發' ? TIAO : HONOR
  if (text === '白') {
    return face(`<rect x="15" y="22" width="30" height="40" rx="3" fill="none" stroke="${TONG}" stroke-width="2.2"/>
    <rect x="20" y="27" width="20" height="30" rx="2" fill="none" stroke="#9fc0dd" stroke-width="1"/>`)
  }
  return face(`<text x="${W / 2}" y="58" text-anchor="middle" font-family="Songti SC, STSong, serif" font-size="40" fill="${color}">${text}</text>`)
}

for (let kind = 0; kind < 34; kind++) {
  let svg
  if (kind < 9) svg = wanTile(kind % 9 + 1)
  else if (kind < 18) svg = tiaoTile(kind % 9 + 1)
  else if (kind < 27) svg = tongTile(kind % 9 + 1)
  else svg = honorTile(kind - 27)
  writeFileSync(resolve(outDir, `${kind}.svg`), svg)
}

// 牌背：深青底 + 金色回纹
const back = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}">
  <defs>
    <linearGradient id="b" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" stop-color="#2f6b57"/>
      <stop offset="1" stop-color="#1e4a3c"/>
    </linearGradient>
  </defs>
  <rect x="1.5" y="1.5" width="${W - 3}" height="${H - 3}" rx="5" fill="#f2ecd8" stroke="#d8cca8" stroke-width="1.2"/>
  <rect x="5" y="5" width="${W - 10}" height="${H - 10}" rx="3.5" fill="url(#b)"/>
  <rect x="10" y="10" width="${W - 20}" height="${H - 20}" rx="2.5" fill="none" stroke="#c9a545" stroke-width="1.1" opacity="0.85"/>
  <circle cx="${W / 2}" cy="${H / 2}" r="9" fill="none" stroke="#c9a545" stroke-width="1.4" opacity="0.9"/>
  <circle cx="${W / 2}" cy="${H / 2}" r="3.2" fill="#c9a545" opacity="0.9"/>
</svg>`
writeFileSync(resolve(outDir, 'back.svg'), back)

console.log(`已生成 34 张牌面 + 牌背 → ${outDir}`)
