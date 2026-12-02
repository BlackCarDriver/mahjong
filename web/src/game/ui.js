import {
  avatarHTML,
  backHTML,
  escapeHTML,
  kindName,
  kindOf,
  meldsHTML,
  riverHTML,
  tileHTML,
  tileImage,
  tileName,
} from './tiles.js'
import { VOICE_ITEMS } from './quickchat.js'
import { withBase } from '../net/base.js'

const SEATS = ['a', 'b', 'c', 'd']
// 牌河朝向：让每家的牌河都顺着自己看牌的方向
const RIVER_ROT = { self: '', top: 'top', left: 'left', right: 'right' }
const SEAT_WIND = { a: '东', b: '南', c: '西', d: '北' }

function nextSeat(seat) {
  const i = SEATS.indexOf(seat)
  return i < 0 ? '' : SEATS[(i + 1) % 4]
}

function prevSeat(seat) {
  const i = SEATS.indexOf(seat)
  return i < 0 ? '' : SEATS[(i + 3) % 4]
}

function fmtDelta(v) {
  const n = Number(v) || 0
  return n > 0 ? `+${n}` : String(n)
}

function seatNick(online, seat) {
  return online.seatAt(seat)?.nick || '空位'
}

export class UI {
  constructor(app, online, { shell, audio }) {
    this.app = app
    this.online = online
    this.shell = shell
    this.audio = audio

    this.mounted = false
    this.selected = -1
    this.handKey = ''
    this.actionsHTML = ''
    this.seatHTML = {}
    this.centerKey = ''
    this.chatKey = ''
    this.chatAtBottom = true
    this.chatNew = false
    this.modalHTML = ''
    this.modalToken = ''
    this.showBoard = false
    this.board = null
    this.boardLoading = false
    this.showSpectators = false
    this.audienceSeat = ''
    this._tickAt = 0
    this._tickSec = -1
    this.timeTurnKey = ''
    this.timeHalfPlayed = false
    this.timeFivePlayed = false
    this.lastBubbleCheck = 0
    this._menuOutside = null
    this.avatarMenuKey = ''
    this._dealRevealTimer = null
    this.dealRevealUntil = 0
  }

  // ============================================================
  // 挂载 / 事件
  // ============================================================

  mount() {
    if (this.mounted) return
    this.app.innerHTML = `
      <div id="game">
        <div id="impact-flash"></div>
        <header id="topbar">
          <div class="top-actions">
            <span id="conn" class="conn">未连接</span>
            <button class="icon-btn" data-act="board" title="排行榜">🏆</button>
            <button class="icon-btn" id="mute-btn" data-act="mute" title="音效">🔊</button>
            <button class="icon-btn" data-act="fullscreen" title="全屏">⛶</button>
          </div>
        </header>
        <div id="table">
          <div id="table-felt">
            <div class="felt-mark" aria-hidden="true">
              <img class="felt-emblem" src="${withBase('/images/table-emblem.webp')}" alt="" draggable="false" />
              <span class="fm-n">東</span><span class="fm-e">南</span><span class="fm-s">西</span><span class="fm-w">北</span>
            </div>
          </div>
          <div class="side top">
            <div id="seat-top" class="seat-slot"></div>
            <div id="tiles-top" class="tile-strip row"></div>
          </div>
          <div class="side left">
            <div id="seat-left" class="seat-slot"></div>
            <div id="tiles-left" class="tile-strip col"></div>
          </div>
          <div class="side right">
            <div id="seat-right" class="seat-slot"></div>
            <div id="tiles-right" class="tile-strip col"></div>
          </div>
          <div id="center-medal">
            <div class="medal">
              <span class="medal-num" data-wall>--</span>
              <span class="medal-label">余牌</span>
            </div>
          </div>
          <div id="center-zone">
            <div id="river-top" class="river-slot top"></div>
            <div id="river-left" class="river-slot left"></div>
            <div id="river-right" class="river-slot right"></div>
            <div id="river-self" class="river-slot self">
              <div id="melds-self"></div>
              <div id="self-river"></div>
            </div>
          </div>
        </div>
        <div id="hand-area">
          <div class="side self">
            <div id="seat-self" class="seat-slot"></div>
          </div>
          <div id="center-status"></div>
          <div id="hand"></div>
          <div id="hand-tips"></div>
        </div>
        <div id="actions"></div>
        <div id="chat-panel" class="folded">
          <div class="chat-head"><span>聊天</span><button class="icon-btn tiny" data-act="chat-fold" title="展开">⌃</button></div>
          <div id="chat-list" class="chat-list"><div class="chat-empty">暂无聊天</div></div>
          <button id="chat-new" class="chat-new" data-act="chat-new">有新消息 ↓</button>
        </div>
        <div id="modal-root"></div>
        <div id="toast"></div>
      </div>
    `
    this.mounted = true
    this.app
      .querySelector('#table-felt')
      ?.style.setProperty('--felt-tex', `url("${withBase('/images/felt.jpg')}")`)
    this.bind()
    this.render()
  }

  bind() {
    this.app.addEventListener('click', (ev) => {
      const tileEl = ev.target.closest('[data-tile]')
      if (tileEl) {
        this.onTileClick(Number(tileEl.dataset.tile), ev)
        return
      }
      const seatEl = ev.target.closest('.seat-card.empty')
      if (seatEl && this.shell) {
        this.audio.prime()
        this.online.sit(seatEl.dataset.seat || '')
        return
      }
      const watchEl = ev.target.closest('[data-watch]')
      if (watchEl) {
        this.online.watch(watchEl.dataset.watch)
        return
      }
      const propEl = ev.target.closest('[data-prop]')
      if (propEl) {
        this.openPropMenu(propEl.dataset.prop, propEl)
        return
      }
      const voiceEl = ev.target.closest('[data-voice]')
      if (voiceEl) {
        this.openVoiceMenu(voiceEl)
        return
      }
      const actEl = ev.target.closest('[data-act]')
      if (actEl) {
        ev.preventDefault()
        this.onAction(actEl.dataset.act, actEl.dataset)
      }
    })
    this.app.addEventListener('dblclick', (ev) => {
      const tileEl = ev.target.closest('#hand [data-tile]')
      if (!tileEl) return
      const id = Number(tileEl.dataset.tile)
      if (!this.online.canDiscard()) return
      this.selected = id
      this.doDiscard()
    })
    this.app.addEventListener(
      'click',
      () => {
        this.audio.prime()
      },
      { once: true },
    )
    window.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter' && this.selected >= 0 && this.online.canDiscard()) {
        ev.preventDefault()
        this.doDiscard()
      }
      if (ev.key === 'Escape') this.selected = -1
    })
  }

  onTileClick(id, ev) {
    if (!this.online.canDiscard()) {
      this.audio.play('click')
      return
    }
    if (this.selected === id) {
      this.selected = -1
      this.audio.play('click')
      this.renderHand()
      this.renderActions()
      return
    }
    this.selected = id
    this.audio.play('select')
    this.renderHand()
    this.renderActions()
  }

  /** 服务端提示：直接把建议的牌选中。 */
  selectHint(hint) {
    const tile = Number(hint?.tile)
    if (!Number.isFinite(tile) || tile < 0) return
    this.selected = tile
    this.renderHand()
    this.renderActions()
  }

  /** 预加载 34 张牌面，避免第一次摸牌闪白。 */
  preloadAssets() {
    for (let kind = 0; kind < 34; kind++) {
      const img = new Image()
      img.src = tileImage(kind * 4)
    }
  }

  doDiscard() {
    if (this.selected < 0) return
    const id = this.selected
    this.selected = -1
    this.audio.play('discard')
    this.online.discard(id)
    this.renderHand()
    this.renderActions()
  }

  onAction(act, data) {
    this.audio.prime()
    switch (act) {
      case 'sit':
        this.online.sit(data.seat || '')
        break
      case 'stand':
        this.online.stand()
        break
      case 'ready':
        this.online.setReady(true)
        break
      case 'unready':
        this.online.setReady(false)
        break
      case 'again':
        this.online.again()
        break
      case 'dismiss-result':
        this.online.dismissResult()
        break
      case 'show-result':
        this.online.showResult()
        break
      case 'gift-close':
        this.online.clearGift()
        break
      case 'board':
        this.openBoard()
        break
      case 'board-close':
        this.showBoard = false
        this.renderModals()
        break
      case 'spectators':
        this.audienceSeat = data.audienceSeat || ''
        this.showSpectators = true
        this.renderModals()
        break
      case 'spectators-close':
        this.showSpectators = false
        this.renderModals()
        break
      case 'mute': {
        const muted = this.audio.toggle()
        this.renderTop()
        if (!muted) this.audio.play('click')
        break
      }
      case 'fullscreen':
        this.shell?.toggleFullscreen?.()
        break
      case 'chat-new':
        this.scrollChatBottom()
        break
      case 'chat-fold': {
        const panel = this.app.querySelector('#chat-panel')
        if (!panel) break
        panel.classList.toggle('folded')
        const folded = panel.classList.contains('folded')
        const btn = panel.querySelector('[data-act="chat-fold"]')
        if (btn) {
          btn.textContent = folded ? '⌃' : '⌄'
          btn.title = folded ? '展开' : '收起'
        }
        if (!folded) this.scrollChatBottom()
        break
      }
      case 'hint':
        this.online.requestHint()
        break
      case 'discard':
        this.doDiscard()
        break
      case 'win':
        this.online.win()
        break
      case 'claim-win':
        this.online.claim('win')
        break
      case 'claim-pong':
        this.online.claim('pong')
        break
      case 'claim-kong':
        this.online.claim('kong')
        break
      case 'claim-pass':
        this.online.claim('pass')
        break
      case 'claim-chow': {
        const [a, b] = String(data.chow || '').split(',').map(Number)
        this.online.claim('chow', [a, b])
        break
      }
      case 'kong': {
        const kind = Number(data.kind)
        this.online.kong(data.mode || 'ankong', kind)
        break
      }
      default:
        break
    }
  }

  // ============================================================
  // 渲染
  // ============================================================

  render() {
    if (!this.mounted) this.mount()
    // 手牌变了（吃碰杠/打出）之后，清掉已经不存在的选中牌
    if (this.selected >= 0 && !(this.online.hand.tiles || []).includes(this.selected)) this.selected = -1
    this.renderTop()
    this.renderSeats()
    this.renderTableTiles()
    this.renderCenter()
    this.renderHand()
    this.renderHandTips()
    this.renderActions()
    this.renderChatPanel()
    this.renderModals()
    this.renderToast()
  }

  renderTop() {
    const conn = this.app.querySelector('#conn')
    if (!conn) return
    const statusMap = {
      idle: '未连接',
      connecting: '连接中…',
      online: '在线',
      reconnecting: '重连中…',
      offline: '离线',
    }
    conn.textContent =
      this.online.status === 'offline' && this.online.error
        ? this.online.error
        : statusMap[this.online.status] || this.online.status
    conn.className = `conn ${this.online.status}`
    const mute = this.app.querySelector('#mute-btn')
    if (mute) mute.textContent = this.audio.muted ? '🔇' : '🔊'
  }

  viewSeat() {
    return this.online.mySeat() || this.online.viewSeat()
  }

  renderSeats() {
    const view = this.viewSeat()
    const map = {
      self: view,
      right: nextSeat(view),
      top: nextSeat(nextSeat(view)),
      left: prevSeat(view),
    }
    for (const [pos, seat] of Object.entries(map)) {
      this.paintSeat(this.app.querySelector(`#seat-${pos}`), seat, pos)
    }
  }

  /** 牌河与各家的牌排：都画在角色卡片外面（牌河贴桌心，牌排贴桌边）。 */
  renderTableTiles() {
    const view = this.viewSeat()
    const map = {
      self: view,
      right: nextSeat(view),
      top: nextSeat(nextSeat(view)),
      left: prevSeat(view),
    }
    const m = this.online.match
    for (const [pos, seat] of Object.entries(map)) {
      const info = this.online.seatAt(seat)
      const discards = info && Array.isArray(info.discards) ? info.discards : []
      const riverSel = pos === 'self' ? '#self-river' : `#river-${pos}`
      this.paintBlock(
        this.app.querySelector(riverSel),
        riverHTML(discards, { highlight: !!m && m.lastDiscard?.seat === seat, rotate: RIVER_ROT[pos] }),
      )
      if (pos === 'self') {
        this.paintBlock(this.app.querySelector('#melds-self'), meldsHTML(info?.melds))
        continue
      }
      this.paintBlock(this.app.querySelector(`#tiles-${pos}`), this.tileStripHTML(seat, info, pos))
    }
  }

  /** 某一家的牌排：副露 + 手里还没打出的牌（结算后摊开）。 */
  tileStripHTML(seat, info, pos) {
    if (!info) return ''
    const m = this.online.match
    const finalHand =
      m?.phase === 'over' && Array.isArray(m.result?.players)
        ? (m.result.players.find((p) => p.seat === seat)?.hand || []).slice()
        : []
    let backs = ''
    if (finalHand.length) {
      backs = `<div class="tile-backs revealed" aria-label="剩余手牌">${this.sortTiles(finalHand)
        .map((id) => tileHTML(id, { mini: true, disabled: true }))
        .join('')}</div>`
    } else if (Number(info.tileCount) > 0) {
      backs = `<div class="tile-backs" aria-hidden="true">${Array.from(
        { length: Math.min(Number(info.tileCount), 14) },
        () => backHTML({ mini: true }),
      ).join('')}</div>`
    }
    const melds = meldsHTML(info.melds)
    if (!melds && !backs) return ''
    return `<div class="strip-inner ${pos}">${backs}${melds}</div>`
  }

  paintBlock(el, html) {
    if (!el) return
    if (el._html === html) return
    el._html = html
    el.innerHTML = html
  }

  paintSeat(el, seat, pos) {
    if (!el) return
    const html = this.seatCard(seat, pos)
    if (el._html === html) return
    el._html = html
    el.innerHTML = html
  }

  seatCard(seat, pos) {
    const info = this.online.seatAt(seat)
    const m = this.online.match
    if (!info) {
      const playing = m && m.phase !== 'over'
      return `<button class="seat-card empty ${pos}" data-seat="${seat}" type="button" ${
        playing ? 'disabled' : ''
      }>
        <span class="empty-plus">＋</span>
        <span class="empty-text">${playing ? '对局中' : '空位'}</span>
        <small>${playing ? '本局结束后可上坐' : ''}</small>
      </button>`
    }
    const isTurn = !!m && m.turn === seat && m.phase === 'playing' && !m.claiming
    const isSelf = seat === this.viewSeat()
    const classes = [
      'seat-card',
      pos,
      isTurn ? 'turn' : '',
      isSelf ? 'is-self' : '',
      info.auto || !info.connected ? 'is-auto' : '',
      info.dealer ? 'dealer' : '',
    ]
      .filter(Boolean)
      .join(' ')
    const watch = !this.online.isPlayer() ? `data-watch="${seat}"` : ''
    const stateBits = []
    if (!info.connected) stateBits.push(this.isWatchingSeat(seat) ? '已离座 · 托管' : '离线 · 托管')
    else if (info.auto) stateBits.push('托管中')
    if (info.ready && (!m || m.phase === 'over' || m.phase === 'countdown')) stateBits.push('已准备')
    const bubble = this.bubbleHTML(this.online.bubbleFor(seat))
    const clock = isTurn ? `<div class="clock" data-clock><span class="clock-num"></span><span class="clock-sec">s</span></div>` : ''
    return `<div class="${classes}" data-seat="${seat}" ${watch}>
      <div class="seat-head">
        <div class="avatar-host" ${
          pos === 'self'
            ? 'data-voice="1" role="button" tabindex="0" aria-label="快捷语音"'
            : `data-prop="${seat}" role="button" tabindex="0" aria-label="对 ${escapeHTML(info.nick)} 使用互动道具"`
        }>
          <span class="turn-ring" aria-hidden="true"></span>
          ${avatarHTML(info, { token: this.online.shell.token, size: 'normal', showFrame: false })}
          ${info.dealer ? '<span class="dealer-pin">庄</span>' : ''}
          ${bubble}
        </div>
        <div class="seat-copy">
          <div class="seat-name">
            <span class="nick">${escapeHTML(info.nick)}</span>
            <span class="badge wind">${SEAT_WIND[seat] || ''}</span>
          </div>
          <div class="seat-meta">
            <span class="points">${info.points}</span><span class="unit">分</span>
            <span class="tile-count"><i></i>${Number(info.tileCount)}</span>
          </div>
          <div class="seat-state">${stateBits.join(' · ')}</div>
        </div>
        ${clock}
      </div>
      ${this.audienceHTML(seat)}
    </div>`
  }

  isWatchingSeat(seat) {
    return (this.online.snap?.spectators || []).some((s) => s.nick === this.online.nick && s.watchSeat === seat)
  }

  audienceHTML(seat) {
    if (!this.online.snap?.settings?.allowSpectatorHands) return ''
    const list = (this.online.snap?.spectators || []).filter((s) => s.watchSeat === seat)
    if (!list.length) return ''
    const shown = list.slice(0, 4)
    const more = list.length - shown.length
    return `<div class="spectator-bar">
      <div class="spec-avatars">${shown
        .map(
          (s) =>
            `<span class="spec-chip" title="${escapeHTML(s.nick)}">${avatarHTML(s, {
              token: this.online.shell.token,
              size: 'tiny',
              showFrame: false,
            })}</span>`,
        )
        .join('')}</div>
      ${more > 0 ? `<button class="spec-more" data-act="spectators" data-audience-seat="${seat}">+${more}</button>` : ''}
    </div>`
  }

  bubbleHTML(b) {
    if (!b) return ''
    if (b.kind === 'emotion') {
      if (!/^https?:\/\//i.test(b.url || '')) return ''
      return `<div class="bubble emotion"><img src="${escapeHTML(b.url)}" alt="${escapeHTML(b.text)}" /></div>`
    }
    return `<div class="bubble text"><span>${escapeHTML(b.text)}</span></div>`
  }

  renderCenter() {
    const m = this.online.match
    const statusEl = this.app.querySelector('#center-status')
    const wallEl = this.app.querySelector('[data-wall]')
    if (!statusEl) return
    if (wallEl) wallEl.textContent = m ? String(m.wallLeft ?? 0) : '--'
    const key = m
      ? `${m.id}:${m.phase}:${m.turn}:${m.claiming}:${m.wallLeft}:${m.lastDiscard?.tile}:${m.dealer}:${m.round}:${m.result ? 'r' : ''}`
      : `none:${this.online.snap?.seated || 0}`
    if (key === this.centerKey) return
    this.centerKey = key

    if (!m) {
      const seated = this.online.snap?.seated || 0
      statusEl.innerHTML = `<div class="center-empty">${seated >= 4 ? '等待玩家准备' : `等待玩家上座（${seated}/4）`}</div>`
      return
    }
    if (m.phase === 'countdown') {
      statusEl.innerHTML = `<div class="countdown" data-countdown>${Math.ceil(this.online.countdownSeconds())}</div><div class="countdown-label">准备开局</div>`
      return
    }
    if (m.phase === 'over') {
      const r = m.result
      const text =
        r?.winKind === 'draw'
          ? '本局流局'
          : r?.winKind === 'zimo'
            ? `${escapeHTML(nickOf(this.online, r.winner))} 自摸`
            : `${escapeHTML(nickOf(this.online, r.winner))} 胡牌`
      statusEl.innerHTML = `<span class="phase-tag over">${text}</span>`
      return
    }
    // 对局中：抢牌窗口优先提示
    if (m.claiming && m.claim) {
      const who = escapeHTML(seatNick(this.online, m.claim.seat))
      const waiting = (m.claim.waiting || []).map((s) => escapeHTML(seatNick(this.online, s))).join('、')
      const tag = m.claim.kind === 'robkong' ? '抢杠胡' : '等待应答'
      statusEl.innerHTML = `<span class="phase-tag claim">${tag}</span> ${who} 打出 <b>${tileName(m.claim.tile)}</b>${
        waiting ? `<small>${waiting} 正在决定</small>` : ''
      }`
    } else {
      const isMine = m.turn === this.online.mySeat()
      statusEl.innerHTML = isMine
        ? `<span class="phase-tag my-turn">轮到你</span><small>${this.handHintText(m)}</small>`
        : `轮到 <b>${escapeHTML(seatNick(this.online, m.turn))}</b><small>庄家 ${escapeHTML(seatNick(this.online, m.dealer))}${
            Number(m.round) > 0 ? ` · 连庄 ${Number(m.round)}` : ''
          }</small>`
    }
  }

  handHintText(m) {
    const tiles = this.online.hand.tiles || []
    if (tiles.length % 3 === 2) {
      if (this.online.canWin()) return '可以自摸，也可以继续打'
      const ting = this.online.hand.ting
      if (ting && Object.keys(ting).length) return '打某张牌即可听牌，点“提示”查看'
      return '请选一张牌打出'
    }
    return ''
  }

  renderHand() {
    const el = this.app.querySelector('#hand')
    if (!el) return
    const h = this.online.hand
    const mySeat = this.online.mySeat()
    const watching = h.watching || (!!h.seat && h.seat !== mySeat)
    const tiles = [...(h.tiles || [])]
    if (!this.online.match) {
      const seated = this.online.snap?.seated || 0
      el.innerHTML = `<div class="hand-empty">${
        mySeat && !watching ? `已上坐 · 等待其他玩家（${seated}/4）` : '上坐后开始游戏'
      }</div>`
      return
    }
    if (watching) {
      if (!h.seat) {
        el.innerHTML = `<div class="hand-empty">本局结束</div>`
        return
      }
      const name = this.online.seatAt(h.seat)?.nick || '玩家'
      if (h.allowed === false || !tiles.length) {
        el.innerHTML = `<div class="spectator-label">观战 · ${escapeHTML(name)} 的牌（房间已关闭观众看牌）</div>
          <div class="hand-cards">${Array.from({ length: Math.min(Number(this.online.seatAt(h.seat)?.tileCount) || 13, 14) }, () =>
            backHTML({}),
          ).join('')}</div>`
        return
      }
      el.innerHTML = `<div class="spectator-label">观战 · 正在看 <b>${escapeHTML(name)}</b> 的牌</div>
        <div class="hand-cards">${this.sortTiles(tiles).map((id) => tileHTML(id, { disabled: true })).join('')}</div>`
      return
    }
    if (!tiles.length) {
      el.innerHTML = `<div class="hand-empty">${this.online.phase() === 'countdown' ? '等待发牌…' : '本局结束'}</div>`
      return
    }
    // 摸到的牌单独放在最右侧，方便“先看摸到什么”
    const drawn = Number(h.drawn)
    const ids = this.sortTiles(tiles)
    let rest = ids
    let drawnId = -1
    if (drawn >= 0 && ids.includes(drawn)) {
      rest = ids.filter((id) => id !== drawn)
      drawnId = drawn
    }
    const canPlay = this.online.canDiscard()
    const key = `${h.matchId}:${h.seat}:${ids.join(',')}:${drawnId}:${canPlay}:${watching}`
    if (key === this.handKey) return
    this.handKey = key
    el.innerHTML = `<div class="hand-cards${canPlay ? ' can-play' : ''}">
      ${rest.map((id) => tileHTML(id, { selected: this.selected === id, disabled: !canPlay })).join('')}
      ${drawnId >= 0 ? `<span class="drawn-gap"></span>${tileHTML(drawnId, { selected: this.selected === drawnId, drawn: true, disabled: !canPlay })}` : ''}
    </div>`
  }

  sortTiles(ids) {
    return [...ids].sort((a, b) => kindOf(a) - kindOf(b) || a - b)
  }

  renderHandTips() {
    const el = this.app.querySelector('#hand-tips')
    if (!el) return
    const h = this.online.hand
    const parts = []
    if (this.selected >= 0) parts.push(`已选 <b>${tileName(this.selected)}</b>，按“出牌”或双击打出`)
    if (h.waits?.length) parts.push(`听：${h.waits.map((k) => kindName(k)).join(' ')}`)
    if (this.selected >= 0 && h.ting) {
      const waits = h.ting[String(kindOf(this.selected))]
      if (waits?.length) parts.push(`打 ${tileName(this.selected)} 听 ${waits.map((k) => kindName(k)).join(' ')}`)
      else parts.push(`打 ${tileName(this.selected)} 不听牌`)
    }
    const html = parts.length ? parts.join(' · ') : ''
    if (el._html === html) return
    el._html = html
    el.innerHTML = html
  }

  renderActions() {
    const el = this.app.querySelector('#actions')
    if (!el) return
    const m = this.online.match
    const mySeat = this.online.mySeat()
    const myInfo = this.online.mySeatInfo()
    const parts = []

    if (!mySeat) {
      const empty = SEATS.some((s) => !this.online.seatAt(s))
      if (m && m.phase !== 'over') {
        parts.push(`<span class="waiting">观战中 · 本局结束后可上坐</span>`)
      } else if (m) {
        if (this.online.resultDismissed) parts.push(`<button class="btn ghost" data-act="show-result">查看结果</button>`)
        if (empty) parts.push(`<button class="btn primary" data-act="sit">上坐</button>`)
        else parts.push(`<span class="waiting">座位已满，等待下一局</span>`)
      } else {
        parts.push(`<button class="btn primary" data-act="sit" ${empty ? '' : 'disabled'}>上坐</button>`)
        if (!empty) parts.push(`<span class="waiting">座位已满，先观战</span>`)
      }
    } else if (!m) {
      const ready = !!this.online.snap?.seats?.[mySeat]?.ready
      parts.push(
        `<button class="btn ${ready ? 'ghost' : 'primary'}" data-act="${ready ? 'unready' : 'ready'}">${ready ? '取消准备' : '准备'}</button>`,
      )
      parts.push(`<button class="btn tiny ghost" data-act="stand">离座</button>`)
    } else if (m.phase === 'countdown') {
      const ready = !!this.online.snap?.seats?.[mySeat]?.ready
      parts.push(`<span class="waiting">${ready ? '已准备，等待开局…' : '等待其他玩家准备…'}</span>`)
      if (ready) parts.push(`<button class="btn tiny ghost" data-act="unready">取消准备</button>`)
      parts.push(`<button class="btn tiny ghost" data-act="stand">离座</button>`)
    } else if (m.phase === 'playing') {
      const claim = this.online.hand.claim
      if (claim) {
        parts.push(this.claimButtonsHTML(claim))
      } else if (this.online.canDiscard()) {
        const opts = this.online.selfOptions()
        if (opts.includes('win')) parts.push(`<button class="btn win" data-act="win">自摸胡</button>`)
        for (const k of this.online.kongs()) {
          const label = k.mode === 'ankong' ? '暗杠' : '加杠'
          parts.push(`<button class="btn kong" data-act="kong" data-mode="${k.mode}" data-kind="${k.kind}">${label} ${kindName(k.kind)}</button>`)
        }
        parts.push(`<button class="btn ghost" data-act="hint">提示</button>`)
        parts.push(`<button class="btn primary" data-act="discard" ${this.selected >= 0 ? '' : 'disabled'}>出牌${
          this.selected >= 0 ? ` ${tileName(this.selected)}` : ''
        }</button>`)
      } else {
        parts.push(`<span class="waiting">等待 ${escapeHTML(seatNick(this.online, m.turn))} ${
          m.claiming ? '决定吃碰杠胡' : '出牌'
        }…</span>`)
      }
    } else if (m.phase === 'over') {
      if (this.online.resultDismissed) parts.push(`<button class="btn ghost" data-act="show-result">查看结果</button>`)
      const ready = !!this.online.snap?.seats?.[mySeat]?.ready
      if (ready) parts.push(`<span class="waiting">已准备，等待其他玩家…</span>`)
      else parts.push(`<button class="btn primary" data-act="again">再来一局</button>`)
      parts.push(`<button class="btn tiny ghost" data-act="stand">离座</button>`)
    } else {
      parts.push(`<span class="waiting">等待中…</span>`)
    }

    const html = parts.join('')
    if (html === this.actionsHTML) return
    this.actionsHTML = html
    el.innerHTML = html
    this._tickSec = -1
  }

  claimButtonsHTML(claim) {
    const opts = claim.options || []
    const out = []
    out.push(`<span class="claim-info">${escapeHTML(seatNick(this.online, claim.from))} 打出 <b>${tileName(claim.tile)}</b></span>`)
    if (opts.includes('win')) out.push(`<button class="btn win" data-act="claim-win">胡</button>`)
    if (opts.includes('kong')) out.push(`<button class="btn kong" data-act="claim-kong">杠</button>`)
    if (opts.includes('pong')) out.push(`<button class="btn primary" data-act="claim-pong">碰</button>`)
    if (opts.includes('chow')) {
      for (const pair of claim.chows || []) {
        out.push(
          `<button class="btn ghost chow" data-act="claim-chow" data-chow="${pair[0]},${pair[1]}">吃 ${kindName(pair[0])}${kindName(
            pair[1],
          )}</button>`,
        )
      }
    }
    out.push(`<button class="btn ghost" data-act="claim-pass">过</button>`)
    return out.join('')
  }

  renderChatPanel() {
    const list = this.app.querySelector('#chat-list')
    if (!list) return
    const chats = this.online.chatLog || []
    if (!chats.length) {
      if (this.chatKey !== 'empty') {
        this.chatKey = 'empty'
        list.innerHTML = '<div class="chat-empty">暂无聊天</div>'
      }
      this.renderChatNew()
      return
    }
    const last = chats[chats.length - 1]
    const key = `${chats.length}:${last.at}:${last.nick}:${last.text}`
    if (key === this.chatKey) {
      this.renderChatNew()
      return
    }
    const wasBottom = this.chatAtBottom !== false
    const prevTop = list.scrollTop
    this.chatKey = key
    list.innerHTML = chats
      .map((c) => {
        const body =
          c.kind === 'emotion' && /^https?:\/\//i.test(c.url || '')
            ? `<img class="chat-emotion" src="${escapeHTML(c.url)}" alt="" />`
            : `<span class="chat-text">${escapeHTML(c.text)}</span>`
        return `<div class="chat-row"><span class="chat-nick">${escapeHTML(c.nick)}：</span>${body}</div>`
      })
      .join('')
    if (wasBottom) {
      list.scrollTop = list.scrollHeight
      this.chatNew = false
      this.chatAtBottom = true
    } else {
      list.scrollTop = Math.min(prevTop, Math.max(0, list.scrollHeight - list.clientHeight))
      this.chatNew = true
    }
    this.renderChatNew()
  }

  renderChatNew() {
    this.app.querySelector('#chat-new')?.classList.toggle('show', !!this.chatNew)
  }

  scrollChatBottom() {
    const list = this.app.querySelector('#chat-list')
    if (!list) return
    list.scrollTop = list.scrollHeight
    this.chatAtBottom = true
    this.chatNew = false
    this.renderChatNew()
  }

  renderModals() {
    const root = this.app.querySelector('#modal-root')
    if (!root) return
    let html = ''
    const m = this.online.match
    if (m?.phase === 'over' && m.result && !this.online.resultDismissed) html += this.resultModalHTML(m.result, m)
    if (this.online.giftNotice) html += this.giftModalHTML(this.online.giftNotice)
    if (this.showBoard) html += this.boardModalHTML()
    if (this.showSpectators) html += this.spectatorsModalHTML()
    const token = this.online.shell.token || ''
    if (html === this.modalHTML && token === this.modalToken) return
    this.modalHTML = html
    this.modalToken = token
    root.innerHTML = html
  }

  resultModalHTML(r, m) {
    const mySeat = this.online.mySeat()
    const me = (r.players || []).find((p) => p.seat === mySeat)
    const won = !!me?.win
    let title = '流局'
    if (r.winKind === 'draw') title = '本局流局'
    else if (me) title = won ? '你胡了' : '你没胡'
    else title = `${nickOf(this.online, r.winner)} ${r.winKind === 'zimo' ? '自摸' : '胡牌'}`
    const titleClass = r.winKind === 'draw' ? 'neutral' : me ? (won ? 'win' : 'lose') : 'neutral'
    const rows = (r.players || [])
      .map(
        (p) => `<div class="result-row ${p.seat === mySeat ? 'me' : ''}">
          ${avatarHTML(p, { token: this.online.shell.token, size: 'tiny', showFrame: false })}
          <span class="rr-name">
            <span class="rr-nick">${escapeHTML(p.nick)}</span>
            <span class="rr-wind">${SEAT_WIND[p.seat] || ''}</span>
            ${p.seat === r.winner ? '<span class="rr-tag win">胡</span>' : ''}
            ${m?.dealer === p.seat ? '<span class="rr-tag dealer">庄</span>' : ''}
            ${p.kongs ? `<small>杠 ${p.kongs}</small>` : ''}
            ${p.waits?.length ? `<small>听 ${p.waits.map((k) => kindName(k)).join(' ')}</small>` : ''}
            ${p.gift ? `<small>赠送+${p.gift}</small>` : ''}
          </span>
          <span class="rr-delta ${p.delta >= 0 ? 'up' : 'down'}">${fmtDelta(p.delta)}</span>
          <span class="rr-points">${p.points} 分</span>
        </div>`,
      )
      .join('')
    const fanItems = (r.items || [])
      .map((it) => `<span class="fan-chip">${escapeHTML(it.name)} <b>${it.fan}</b></span>`)
      .join('')
    const myReady = !!mySeat && !!this.online.snap?.seats?.[mySeat]?.ready
    const kindLabel =
      r.winKind === 'zimo' ? '自摸' : r.winKind === 'robkong' ? '抢杠胡' : r.winKind === 'draw' ? '流局' : '点炮'
    const stamp =
      r.winKind === 'draw'
        ? ''
        : `<img class="result-stamp" src="${withBase('/images/stamp-win.webp')}" alt="胡" draggable="false" />`
    return `<div class="modal-mask">
      <div class="panel result-panel">
        <button class="icon-btn result-close" data-act="dismiss-result" title="关闭">✕</button>
        ${stamp}
        <div class="result-title ${titleClass}">${escapeHTML(title)}</div>
        <div class="result-sub">
          <span class="kind-tag">${kindLabel}</span>
          ${r.winKind !== 'draw' ? `<span>${escapeHTML(nickOf(this.online, r.winner))} 胡 <b>${tileName(r.winTile)}</b></span>` : ''}
          ${r.from ? `<span>点炮 ${escapeHTML(nickOf(this.online, r.from))}</span>` : ''}
        </div>
        ${fanItems ? `<div class="fan-row"><span class="fan-total">${r.fan} 番</span>${fanItems}</div>` : ''}
        <div class="mult-breakdown">
          <span>底分 ${r.base}</span>
          ${r.tax ? `<span>大额抽水 -${r.tax}</span>` : ''}
          ${r.fixedRake ? `<span>固定抽水 -${r.fixedRake}</span>` : ''}
          ${r.refund ? `<span>封顶退还 ${r.refund}</span>` : ''}
        </div>
        <div class="result-rows">${rows}</div>
        <div class="panel-actions">
          ${
            mySeat
              ? myReady
                ? `<span class="waiting">已准备，等待其他玩家…</span>`
                : `<button class="btn primary" data-act="again">再来一局</button>`
              : SEATS.some((s) => !this.online.seatAt(s))
                ? `<button class="btn primary" data-act="sit">上坐</button>`
                : `<span class="waiting">等待空位</span>`
          }
          <button class="btn ghost" data-act="dismiss-result">留在房间</button>
        </div>
      </div>
    </div>`
  }

  giftModalHTML(g) {
    return `<div class="modal-mask gift-mask">
      <div class="panel gift-panel">
        <div class="gift-title">获得积分</div>
        <div class="gift-amount">+${g.amount}</div>
        <div class="gift-reason">${escapeHTML(g.reason)}</div>
        <div class="gift-points">当前积分：${g.points} 分</div>
        <button class="btn primary" data-act="gift-close">知道了</button>
      </div>
    </div>`
  }

  boardModalHTML() {
    const data = this.board
    let body = `<div class="board-loading">${this.boardLoading ? '加载中…' : '排行榜加载失败'}</div>`
    if (data) {
      const rows = (data.rows || [])
        .map(
          (r, i) => `<div class="board-row ${r.nick === this.online.nick ? 'me' : ''}">
            <span class="rank">${r.rank || i + 1}</span>
            ${avatarHTML({ nick: r.nick, avatar: r.avatar }, { token: this.online.shell.token, size: 'tiny' })}
            <span class="b-name">${escapeHTML(r.nick)}</span>
            <span class="b-points">${r.points} 分</span>
            <span class="b-record">${r.wins}胜 ${r.losses}负</span>
          </div>`,
        )
        .join('')
      body = rows || '<div class="board-loading">还没有人上榜</div>'
    }
    return `<div class="modal-mask"><div class="panel board-panel">
      <div class="panel-head"><h3>积分排行榜</h3><button class="icon-btn" data-act="board-close">✕</button></div>
      <div class="board-list">${body}</div>
      ${data?.me ? `<div class="board-me">我的排名：第 ${data.me.rank} 名 · ${data.me.points} 分</div>` : ''}
    </div></div>`
  }

  spectatorsModalHTML() {
    const all = this.online.snap?.spectators || []
    const list = this.audienceSeat ? all.filter((s) => s.watchSeat === this.audienceSeat) : all
    return `<div class="modal-mask"><div class="panel spec-panel">
      <div class="panel-head"><h3>观众 ${list.length}</h3><button class="icon-btn" data-act="spectators-close">✕</button></div>
      <div class="spec-grid">${list
        .map(
          (s) => `<div class="spec-cell">${avatarHTML(s, {
            token: this.online.shell.token,
            size: 'small',
            showFrame: false,
          })}<span>${escapeHTML(s.nick)}</span></div>`,
        )
        .join('')}</div>
    </div></div>`
  }

  renderToast() {
    const el = this.app.querySelector('#toast')
    if (!el) return
    if (this.online.toast) {
      el.textContent = this.online.toast.text
      el.classList.add('show')
    } else {
      el.classList.remove('show')
    }
  }

  async openBoard() {
    this.showBoard = true
    this.board = null
    this.boardLoading = true
    this.renderModals()
    this.board = await this.online.fetchBoard()
    this.boardLoading = false
    this.renderModals()
  }

  // ============================================================
  // 服务端事件 → 音效 / 特效
  // ============================================================

  onEvent(evt, data) {
    switch (evt) {
      case 'countdown':
        this.audio.play('click')
        break
      case 'deal':
        this.audio.play('deal')
        this.flash('dealing', 700)
        break
      case 'draw':
        this.audio.play('draw')
        break
      case 'discard':
        this.audio.play('discard')
        this.flash('discarded', 320)
        break
      case 'meld': {
        const type = data?.meld?.type
        const seat = data?.seat || ''
        if (type === 'kong' || type === 'ankong' || type === 'addkong') {
          this.audio.play('kong')
          this.burst(seat, 'kong')
          this.flashImpact(0.32)
        } else if (type === 'pong') {
          this.audio.play('pong')
          this.burst(seat, 'pong')
        } else {
          this.audio.play('chow')
          this.burst(seat, 'chow')
        }
        break
      }
      case 'claim-open':
        this.audio.play('claim')
        if (this.online.canClaim()) this.online.showToast('可以吃碰杠胡，请选择或直接过', 2600)
        break
      case 'turn':
        if (data?.seat && data.seat === this.online.mySeat()) this.audio.play('turn')
        break
      case 'result': {
        const result = data?.result
        const me = (result?.players || []).find((p) => p.seat === this.online.mySeat())
        if (result?.winKind === 'draw') this.audio.play('drawgame')
        else if (me) this.audio.play(me.win ? 'win' : 'lose')
        else this.audio.play('win')
        this.online.resultDismissed = false
        this.selected = -1
        break
      }
      case 'prop':
        this.playPropEffect(data?.kind, data?.fromSeat, data?.toSeat)
        break
      case 'sfx':
        if (data?.kind === 'chat') this.audio.play('chat')
        break
      default:
        break
    }
    this.render()
  }

  flash(cls, ms) {
    const el = this.app.querySelector('#table')
    if (!el) return
    el.classList.add(cls)
    setTimeout(() => el.classList.remove(cls), ms)
  }

  flashImpact(strength = 0.3) {
    const el = this.app.querySelector('#impact-flash')
    if (!el) return
    el.style.setProperty('--impact', String(strength))
    el.classList.remove('on')
    void el.offsetWidth
    el.classList.add('on')
    clearTimeout(this._impactTimer)
    this._impactTimer = setTimeout(() => el.classList.remove('on'), 300)
  }

  // ============================================================
  // 互动道具 / 快捷语音
  // ============================================================

  static PROP_ITEMS = [
    { id: 'rose', emoji: '🌹', label: '送花' },
    { id: 'tomato', emoji: '🍅', label: '扔番茄' },
    { id: 'water', emoji: '💧', label: '泼水' },
    { id: 'slipper', emoji: '🩴', label: '扔拖鞋' },
  ]

  fxLayer() {
    let el = document.getElementById('mj-fx-layer')
    if (!el) {
      el = document.createElement('div')
      el.id = 'mj-fx-layer'
      el.className = 'fx-layer'
      document.body.appendChild(el)
    }
    return el
  }

  _avatarEl(seat) {
    if (!seat) return null
    return this.app.querySelector(`.seat-card[data-seat="${seat}"] .avatar-host`)
  }

  openPropMenu(seat, anchorEl) {
    if (!seat || !this.online.isPlayer()) return
    this._openAvatarMenu({
      items: UI.PROP_ITEMS,
      anchorEl,
      attr: 'prop',
      key: `prop:${seat}`,
      onPick: (kind) => this.online.sendProp(this.online.seatAt(seat)?.nick || '', kind),
    })
  }

  openVoiceMenu(anchorEl) {
    if (!this.online.isPlayer()) return
    this._openAvatarMenu({
      items: VOICE_ITEMS,
      anchorEl,
      attr: 'voice',
      key: 'voice',
      onPick: (key) => this.online.sendQuickVoice(key),
    })
  }

  _openAvatarMenu({ items, anchorEl, attr, key, onPick }) {
    this.closeAvatarMenu()
    const layer = this.fxLayer()
    const r = anchorEl.getBoundingClientRect()
    const menu = document.createElement('div')
    menu.className = 'prop-menu'
    menu.innerHTML = `<div class="prop-menu-row${items.some((i) => i.text) ? ' is-text' : ''}">${items
      .map((item) => {
        const label = escapeHTML(item.label || item.text || item.id)
        const inner = item.text ? `<span class="prop-text">${escapeHTML(item.text)}</span>` : `<span class="prop-emoji">${item.emoji}</span>`
        return `<button class="prop-btn${item.text ? ' is-text' : ''}" data-menu-kind="${attr}:${item.id}" type="button" title="${label}">${inner}</button>`
      })
      .join('')}</div>`
    menu.addEventListener('click', (ev) => {
      const btn = ev.target.closest('[data-menu-kind]')
      if (!btn) return
      ev.stopPropagation()
      onPick(String(btn.dataset.menuKind).slice(attr.length + 1))
      this.closeAvatarMenu()
    })
    layer.appendChild(menu)
    const mw = menu.offsetWidth
    const mh = menu.offsetHeight
    const margin = 8
    const gap = 10
    let left = r.left + r.width / 2
    let top = r.top - gap - mh
    if (top < margin) top = r.bottom + gap
    left = Math.min(Math.max(left, margin + mw / 2), window.innerWidth - margin - mw / 2)
    menu.style.left = `${Math.round(left)}px`
    menu.style.top = `${Math.round(top)}px`
    menu.style.transform = 'translate(-50%, 0)'
    this.avatarMenuKey = key
    this._menuOutside = (ev) => {
      const t = ev.target
      if (!t.closest?.('.prop-menu') && !t.closest?.('[data-prop]') && !t.closest?.('[data-voice]')) this.closeAvatarMenu()
    }
    setTimeout(() => document.addEventListener('pointerdown', this._menuOutside), 0)
  }

  closeAvatarMenu() {
    this.fxLayer()
      .querySelector('.prop-menu')
      ?.remove()
    this.avatarMenuKey = ''
    if (this._menuOutside) {
      document.removeEventListener('pointerdown', this._menuOutside)
      this._menuOutside = null
    }
  }

  playPropEffect(kind, fromSeat, toSeat) {
    if (!toSeat) return
    const toEl = this._avatarEl(toSeat)
    if (!toEl) return
    const fromEl = this._avatarEl(fromSeat) || toEl
    this.audio.play('prop')
    const to = toEl.getBoundingClientRect()
    const from = fromEl.getBoundingClientRect()
    const emoji = UI.PROP_ITEMS.find((i) => i.id === kind)?.emoji || '🎁'
    const layer = this.fxLayer()
    const fly = document.createElement('div')
    fly.className = 'fx-fly'
    fly.textContent = emoji
    fly.style.left = `${from.left + from.width / 2}px`
    fly.style.top = `${from.top + from.height / 2}px`
    fly.style.setProperty('--dx', `${to.left + to.width / 2 - (from.left + from.width / 2)}px`)
    fly.style.setProperty('--dy', `${to.top + to.height / 2 - (from.top + from.height / 2)}px`)
    layer.appendChild(fly)
    toEl.classList.remove('fx-hit')
    void toEl.offsetWidth
    setTimeout(() => toEl.classList.add('fx-hit'), 320)
    setTimeout(() => {
      fly.remove()
      toEl.classList.remove('fx-hit')
    }, 1400)
  }

  // ============================================================
  // 每帧更新：只改时钟文字
  // ============================================================

  tick() {
    if (!this.mounted) return
    const now = performance.now()
    if (now - this._tickAt < 250) return
    this._tickAt = now
    const sec = Math.ceil(this.online.remainingSeconds())
    if (sec !== this._tickSec) {
      this._tickSec = sec
      const urgent = sec <= 5
      for (const el of this.app.querySelectorAll('[data-clock]')) {
        const num = el.querySelector('.clock-num')
        if (num) num.textContent = Math.max(0, sec)
        el.classList.toggle('urgent', urgent)
      }
      const cd = this.app.querySelector('[data-countdown]')
      if (cd) cd.textContent = Math.max(0, Math.ceil(this.online.countdownSeconds() || this.online.remainingSeconds()))

      // 当前行动者的头像环按剩余时间收缩
      const m = this.online.match
      const active = m?.phase === 'playing' ? (m.claiming ? m.claim?.seat : m.turn) : ''
      const total = m?.claiming
        ? Number(this.online.snap?.settings?.claimSeconds) || 8
        : Number(this.online.snap?.settings?.turnSeconds) || 15
      const pct = Math.max(0, Math.min(100, (sec / total) * 100))
      for (const card of this.app.querySelectorAll('.seat-card[data-seat]')) {
        const on = !!active && card.dataset.seat === active
        card.style.setProperty('--turn-p', on ? String(pct) : '0')
        card.classList.toggle('counting', on)
      }
    }

    const turnKey = `${this.online.match?.id || 0}:${this.online.match?.turn || ''}:${this.online.match?.claiming ? 1 : 0}`
    if (turnKey !== this.timeTurnKey) {
      this.timeTurnKey = turnKey
      this.timeHalfPlayed = false
      this.timeFivePlayed = false
    }
    if (this.online.phase() === 'playing' && (this.online.isMyTurn() || this.online.canClaim())) {
      const total = Number(this.online.snap?.settings?.turnSeconds) || 15
      const half = Math.ceil(total / 2)
      if (sec === half && !this.timeHalfPlayed) {
        this.timeHalfPlayed = true
        this.audio.play('time')
      }
      if (sec === 5 && !this.timeFivePlayed) {
        this.timeFivePlayed = true
        this.audio.play('timeup')
      }
    }

    const ts = Date.now()
    if (ts - this.lastBubbleCheck > 900) {
      this.lastBubbleCheck = ts
      let expired = false
      for (const [seat, b] of Object.entries(this.online.bubbles || {})) {
        if (ts - b.at > 7000) {
          delete this.online.bubbles[seat]
          expired = true
        }
      }
      if (expired) this.renderSeats()
    }
    if (this.online.toast && this.online.toast.until < ts) {
      this.online.toast = null
      this.renderToast()
      this.renderActions()
    }
  }
}

function nickOf(online, seat) {
  return online.seatAt(seat)?.nick || ''
}

export { nextSeat, prevSeat }
