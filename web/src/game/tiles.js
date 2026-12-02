import { withBase } from '../net/base.js'

/** 牌 id（0..135）→ 牌种（0..33）。同一种牌四张共用一张图。 */
export function kindOf(id) {
  return Math.floor(Number(id) / 4)
}

export const TILE_BACK = withBase('/images/tile-back.jpg')

export function tileImage(id) {
  return withBase(`/tiles/${kindOf(id)}.svg`)
}

const NAMES = [
  '一万', '二万', '三万', '四万', '五万', '六万', '七万', '八万', '九万',
  '一条', '二条', '三条', '四条', '五条', '六条', '七条', '八条', '九条',
  '一筒', '二筒', '三筒', '四筒', '五筒', '六筒', '七筒', '八筒', '九筒',
  '东', '南', '西', '北', '中', '发', '白',
]

export function kindName(kind) {
  const k = Number(kind)
  if (!Number.isFinite(k) || k < 0 || k > 33) return '?'
  return NAMES[k]
}

export function tileName(id) {
  return kindName(kindOf(id))
}

export function escapeHTML(text) {
  return String(text ?? '').replace(/[&<>"']/g, (c) => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;',
  })[c])
}

/**
 * 一张牌。
 * @param {number} id 牌 id
 * @param {{small?: boolean, mini?: boolean, back?: boolean, selected?: boolean, drawn?: boolean,
 *          dim?: boolean, disabled?: boolean, hot?: boolean, label?: boolean}} opts
 */
export function tileHTML(id, opts = {}) {
  const { small, mini, back, selected, drawn, dim, disabled, hot, label } = opts
  const cls = ['tile']
  if (small) cls.push('small')
  if (mini) cls.push('mini')
  if (selected) cls.push('selected')
  if (drawn) cls.push('drawn')
  if (dim) cls.push('dim')
  if (hot) cls.push('hot')
  const src = back ? TILE_BACK : tileImage(id)
  const name = back ? '牌背' : tileName(id)
  const tag = disabled ? 'span' : 'button'
  const attrs = disabled
    ? ''
    : ` type="button" data-tile="${id}" aria-pressed="${selected ? 'true' : 'false'}"`
  return `<${tag} class="${cls.join(' ')}"${attrs} title="${name}" aria-label="${name}">
    <img src="${src}" alt="${name}" draggable="false" loading="lazy" />
    ${label ? `<span class="tile-label">${name}</span>` : ''}
  </${tag}>`
}

export function backHTML(opts = {}) {
  const { small, mini } = opts
  const cls = ['tile', 'back']
  if (small) cls.push('small')
  if (mini) cls.push('mini')
  return `<span class="${cls.join(' ')}"><img src="${TILE_BACK}" alt="牌背" draggable="false" /></span>`
}

const MELD_LABEL = { pong: '碰', kong: '杠', chow: '吃', ankong: '暗杠', addkong: '加杠' }

/** 一组副露（碰/吃/杠），暗杠把中间两张盖住。 */
export function meldHTML(meld, opts = {}) {
  if (!meld) return ''
  const tiles = Array.isArray(meld.tiles) ? meld.tiles : []
  const hideMiddle = meld.type === 'ankong' || meld.type === 'addkong'
  const inner = tiles
    .map((id, i) => {
      if (hideMiddle && i === 1) return backHTML({ mini: true })
      if (hideMiddle && i === 2 && meld.type === 'addkong') return backHTML({ mini: true })
      return tileHTML(id, { mini: true, disabled: true })
    })
    .join('')
  return `<div class="meld ${meld.type}${opts.small ? ' small' : ''}" title="${MELD_LABEL[meld.type] || '副露'}">
    <span class="meld-tag">${MELD_LABEL[meld.type] || '副露'}</span>
    <div class="meld-tiles">${inner}</div>
  </div>`
}

export function meldsHTML(melds) {
  if (!Array.isArray(melds) || !melds.length) return ''
  return `<div class="melds">${melds.map((m) => meldHTML(m)).join('')}</div>`
}

/** 牌河：一行 6 张换行，最后的牌高亮。rotate 让牌朝对应玩家的方向。 */
export function riverHTML(discards, opts = {}) {
  const list = Array.isArray(discards) ? discards : []
  if (!list.length) return ''
  const last = opts.lastIndex >= 0 ? opts.lastIndex : list.length - 1
  const tiles = list
    .map((id, i) => tileHTML(id, { mini: true, disabled: true, hot: i === last && opts.highlight }))
    .join('')
  const dense = list.length > 20 ? ' dense' : ''
  const rot = opts.rotate ? ` rot-${opts.rotate}` : ''
  return `<div class="river${dense}${rot}">${tiles}</div>`
}

export function waithintHTML(ting) {
  if (!ting || typeof ting !== 'object') return ''
  const parts = Object.entries(ting).map(([kind, waits]) => {
    const names = (waits || []).map((k) => kindName(k)).join(' ')
    return `<span class="ting-item"><b>${kindName(kind)}</b> → ${escapeHTML(names)}</span>`
  })
  if (!parts.length) return ''
  return `<div class="ting-hint">${parts.join('')}</div>`
}

/** 头像：沿用聊天室头像/头像框约定。 */
export function avatarHTML(info, opts = {}) {
  const { token, size = 'normal', showFrame = true } = opts
  const nick = escapeHTML(info?.nick || '玩家')
  const avatar = info?.avatar || ''
  const frame = showFrame ? info?.frame || '' : ''
  const suffix = token ? `&token=${encodeURIComponent(token)}` : ''
  const img = avatar
    ? `<img class="avatar-img" src="${escapeHTML(proxyURL(avatar, suffix))}" alt="${nick}" draggable="false" />`
    : `<span class="avatar-fallback">${nick.slice(0, 1)}</span>`
  const frameImg = frame
    ? `<img class="avatar-frame" src="${escapeHTML(proxyURL(frame, suffix))}" alt="" draggable="false" />`
    : ''
  return `<span class="avatar size-${size}">${img}${frameImg}</span>`
}

function proxyURL(url, suffix) {
  if (!/^https?:\/\//i.test(url)) return url
  return withBase(`/api/avatar?url=${encodeURIComponent(url)}${suffix}`)
}
