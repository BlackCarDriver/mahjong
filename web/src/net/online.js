import { withBase } from './base.js'
import { GameSocket } from './socket.js'

const RECONNECT_DELAYS = [1200, 2500, 5000, 9000, 15000]
const BUBBLE_MS = 7000

export const SEATS = ['a', 'b', 'c', 'd']

/**
 * 麻将联机模型。
 *
 * 服务端权威：牌墙、手牌、副露、轮次、计时、结算都在 Go 服务端；
 * 这里只保存快照、维护连接/重连、把操作发出去，并把服务端事件转成 UI 需要的提示。
 */
export class OnlineClient {
  constructor({ shell, onChange, onToast, onSfx, onEvent, onIdentity, onHint } = {}) {
    this.shell = shell
    this.onChange = onChange || (() => {})
    this.onToast = onToast || (() => {})
    this.onSfx = onSfx || (() => {})
    this.onEvent = onEvent || (() => {})
    this.onIdentity = onIdentity || (() => {})
    this.onHint = onHint || (() => {})

    this.status = 'idle' // idle | connecting | online | reconnecting | offline
    this.error = ''
    this.nick = ''
    this.avatar = ''
    this.frame = ''
    this.points = 0
    this.admin = false
    this.allowSpectatorHands = true
    this.fullscreen = false

    this.snap = null
    this.match = null
    this.hand = emptyHand()
    this.clockOffset = 0

    this.bubbles = {}
    this.chatLog = []
    this.toast = null
    this.giftNotice = null

    this.retry = 0
    this.retryTimer = null
    this.token = ''
    this.lastMatchId = 0
    this.lastPhase = ''
    this.lastTurnKey = ''
    this.lastDiscardKey = ''
    this.lastMeldKey = ''
    this.lastResultKey = ''
    this.lastClaimKey = ''
    this.resultDismissed = false
    // 首次进入连接时，不自动弹出已经结束的旧牌局结果。
    this.initialState = true

    this.socket = new GameSocket({
      onOpen: () => this._onOpen(),
      onMessage: (msg) => this._onMessage(msg),
      onClose: (event, fatal) => this._onClose(event, fatal),
      onError: (text) => this._setError(text),
    })
    this._offShell = shell.onChange((evt) => this._onShell(evt))
  }

  // ============================================================
  // 连接
  // ============================================================

  start() {
    if (this.status === 'online') return
    this.status = 'connecting'
    this.error = ''
    this.shell.start()
    if (this.shell.token) this._connect()
    this.onChange()
  }

  reconnect() {
    if (this.status === 'online') return
    clearTimeout(this.retryTimer)
    this.retry = 0
    this.status = 'connecting'
    this.error = ''
    this._connect()
  }

  _connect() {
    this.retry = 0
    if (!this.shell.token) return
    this.token = this.shell.token
    this.socket.connect(this.token)
    this.onChange()
  }

  _onOpen() {
    this.status = 'online'
    this.error = ''
    this.retry = 0
    this.onChange()
  }

  _onClose(event, fatal) {
    if (this.status === 'idle') return
    if (fatal) {
      clearTimeout(this.retryTimer)
      this.status = 'offline'
      this.error =
        event.code === 4001
          ? '房间已关闭'
          : event.code === 4002
            ? '同一身份在别处登录'
            : `连接被拒绝（${event.code}）`
      this.onChange()
      return
    }
    this.status = 'reconnecting'
    if (this.shell.tokenRemain() < 120) this.shell.requestToken()
    const delay = RECONNECT_DELAYS[Math.min(this.retry, RECONNECT_DELAYS.length - 1)]
    this.retry += 1
    clearTimeout(this.retryTimer)
    this.retryTimer = setTimeout(() => {
      if (!this.shell.token) {
        this.shell.requestToken()
        this.retryTimer = setTimeout(() => this._connect(), 1200)
      } else {
        this._connect()
      }
    }, delay)
    this.onChange()
  }

  _onShell(evt) {
    if (evt.type === 'token') {
      if (evt.token === this.token && this.socket.connected) return
      this.status = this.status === 'idle' ? 'connecting' : this.status
      this._connect()
    } else if (evt.type === 'no-ticket' || evt.type === 'error') {
      this.status = 'offline'
      this.setError(evt.message || this.shell.lastError || '无法取得身份')
    } else if (evt.type === 'init' || evt.type === 'roomstate') {
      this.onChange()
    } else if (evt.type === 'fullscreen') {
      this.fullscreen = !!evt.value
      this.onChange()
    }
  }

  _setError(text) {
    if (!text) return
    this.error = text
    if (this.status !== 'online') this.status = 'offline'
    this.onChange()
  }

  setError(text) {
    this._setError(text)
  }

  sendProp(to, kind) {
    if (!to || !kind) return false
    return this.socket.send({ type: 'prop', to, kind })
  }

  sendQuickVoice(key) {
    if (!key) return false
    return this.socket.send({ type: 'quick_voice', key })
  }

  // ============================================================
  // 服务端消息
  // ============================================================

  _onMessage(msg) {
    switch (msg.type) {
      case 'welcome':
        this.nick = msg.nick || this.nick
        this.avatar = msg.avatar || ''
        this.frame = msg.frame || ''
        this.points = Number(msg.points) || 0
        this.admin = msg.admin === true
        this.allowSpectatorHands = msg.allowSpectatorHands !== false
        this.clockOffset = (msg.serverNow || Date.now()) - Date.now()
        this.onIdentity({ nick: this.nick, admin: this.admin, points: this.points })
        this.onChange()
        break
      case 'state':
        this._applyState(msg)
        break
      case 'hand':
        this._applyHand(msg)
        break
      case 'hint':
        this.onHint({ tile: Number(msg.tile), waits: Array.isArray(msg.waits) ? msg.waits : [] })
        this.onToast('提示：打这张更容易听牌')
        break
      case 'chat':
        this._onChat(msg)
        break
      case 'emotion':
        this._onEmotion(msg)
        break
      case 'prop':
        this.onEvent('prop', msg)
        break
      case 'voice':
        this.onSfx(`quick:${msg.key}`)
        break
      case 'gift':
        this.giftNotice = {
          amount: Number(msg.amount) || 0,
          reason: String(msg.reason || '赠送'),
          points: Number(msg.points) || 0,
        }
        this.onChange()
        break
      case 'error':
        this.onToast(msg.message || '操作失败')
        break
    }
  }

  _applyState(msg) {
    this.clockOffset = (msg.serverNow || Date.now()) - Date.now()
    const oldSnap = this.snap
    const oldMatch = this.match
    this.snap = msg
    this.match = msg.match || null
    for (const k of SEATS) {
      const s = msg.seats?.[k]
      if (s && s.nick === this.nick) {
        const p = Number(s.points)
        if (Number.isFinite(p)) this.points = p
        break
      }
    }
    if (!this.match) {
      this.hand = emptyHand()
      this.resultDismissed = false
      this._resetMatchKeys()
      this.initialState = false
      this.onChange()
      return
    }

    const m = this.match
    const initialOver = this.initialState && m.phase === 'over' && !!m.result
    this.initialState = false
    if (m.id !== this.lastMatchId) {
      this.lastMatchId = m.id
      this._resetMatchKeys()
      this.onEvent('match', { match: m })
    }
    if (initialOver) {
      this.resultDismissed = true
      this.lastResultKey = this._resultKey(m)
    }

    // 阶段切换
    if (m.phase !== this.lastPhase) {
      this.lastPhase = m.phase
      if (m.phase === 'countdown') this.onEvent('countdown', { match: m })
      if (m.phase === 'playing') this.onEvent('deal', { match: m })
    }
    // 轮到谁
    const turnKey = `${m.phase}:${m.turn || ''}:${m.claiming ? 1 : 0}`
    if (turnKey !== this.lastTurnKey) {
      this.lastTurnKey = turnKey
      if (m.turn) this.onEvent('turn', { turn: m.turn, seat: m.turn })
    }
    // 打出的牌
    const discardKey = m.lastDiscard ? `${m.lastDiscard.seat}:${m.lastDiscard.tile}:${m.deadline}` : ''
    if (discardKey && discardKey !== this.lastDiscardKey) {
      this.lastDiscardKey = discardKey
      this.onEvent('discard', { discard: m.lastDiscard, match: m })
    }
    // 副露变化（碰/杠/吃）
    const meldKey = SEATS.map((s) => (msg.seats?.[s]?.melds || []).map((x) => `${x.type}${x.kind}`).join('.')).join('|')
    if (meldKey !== this.lastMeldKey) {
      const grew = this._meldGrowth(oldSnap, msg)
      this.lastMeldKey = meldKey
      for (const item of grew) this.onEvent('meld', item)
    }
    // 抢牌窗口（吃碰杠胡）
    const claimKey = m.claim ? `${m.claim.seat}:${m.claim.tile}:${m.claim.kind}` : ''
    if (claimKey && claimKey !== this.lastClaimKey) {
      this.lastClaimKey = claimKey
      this.onEvent('claim-open', { claim: m.claim, match: m })
    }
    if (!claimKey) this.lastClaimKey = ''
    if (m.result) {
      const rk = this._resultKey(m)
      if (rk !== this.lastResultKey) {
        this.lastResultKey = rk
        this.onEvent('result', { match: m, result: m.result })
      }
    }
    if (msg.closed) this.setError('房间已关闭')
    this.onChange()
  }

  _meldGrowth(oldSnap, msg) {
    const out = []
    const order = { pong: '碰', kong: '杠', addkong: '加杠', ankong: '暗杠', chow: '吃' }
    for (const seat of SEATS) {
      const before = oldSnap?.seats?.[seat]?.melds || []
      const after = msg.seats?.[seat]?.melds || []
      if (after.length <= before.length) continue
      const meld = after[after.length - 1]
      out.push({ seat, meld, label: order[meld.type] || '副露' })
    }
    return out
  }

  _resultKey(m) {
    return `${m.id}:${m.result?.winKind}:${m.result?.winner}:${m.result?.fan}`
  }

  _resetMatchKeys() {
    this.lastPhase = ''
    this.lastTurnKey = ''
    this.lastDiscardKey = ''
    this.lastMeldKey = ''
    this.lastResultKey = ''
    this.lastClaimKey = ''
  }

  _applyHand(msg) {
    this.hand = {
      tiles: Array.isArray(msg.tiles) ? msg.tiles : [],
      melds: Array.isArray(msg.melds) ? msg.melds : [],
      seat: msg.seat || '',
      allowed: msg.allowed !== false,
      watching: msg.watching === true,
      auto: msg.auto === true,
      matchId: msg.matchId || 0,
      phase: msg.phase || '',
      drawn: Number.isFinite(msg.drawn) ? msg.drawn : -1,
      claim: msg.claim || null,
      options: Array.isArray(msg.options) ? msg.options : [],
      ting: msg.ting || null,
      waits: Array.isArray(msg.waits) ? msg.waits : [],
    }
    if (msg.type === 'hand' && msg.phase === 'playing' && this.hand.drawn >= 0 && !this.hand.watching) {
      this.onEvent('draw', { tile: this.hand.drawn })
    }
    this.onChange()
  }

  _onChat(msg) {
    const seat = this.seatOfNick(msg.nick)
    const at = Date.now()
    const seated = msg.seated === true
    const entry = {
      kind: 'text',
      nick: String(msg.nick || ''),
      text: String(msg.text || '').slice(0, 160),
      avatar: String(msg.avatar || ''),
      frame: String(msg.frame || ''),
      seated,
      at,
    }
    this.chatLog.push(entry)
    if (this.chatLog.length > 100) this.chatLog = this.chatLog.slice(-100)
    if (seat && entry.seated) this.bubbles[seat] = { kind: 'text', text: entry.text, at }
    if (entry.nick && entry.nick !== this.nick) this.onEvent('sfx', { kind: 'chat' })
    this.onChange()
  }

  _onEmotion(msg) {
    const seat = this.seatOfNick(msg.nick)
    const at = Date.now()
    const entry = {
      kind: 'emotion',
      nick: String(msg.nick || ''),
      text: String(msg.text || ''),
      url: String(msg.url || ''),
      avatar: String(msg.avatar || ''),
      frame: String(msg.frame || ''),
      seated: msg.seated !== false,
      at,
    }
    this.chatLog.push(entry)
    if (this.chatLog.length > 100) this.chatLog = this.chatLog.slice(-100)
    if (seat && entry.seated && /^https?:\/\//i.test(entry.url)) {
      this.bubbles[seat] = {
        kind: 'emotion',
        url: entry.url,
        text: entry.text,
        width: msg.width || '',
        height: msg.height || '',
        at,
      }
    }
    if (entry.nick && entry.nick !== this.nick) this.onEvent('sfx', { kind: 'chat' })
    this.onChange()
  }

  // ============================================================
  // 派生状态
  // ============================================================

  serverNow() {
    return Date.now() + this.clockOffset
  }

  seatOfNick(nick) {
    if (!this.snap || !nick) return ''
    for (const k of SEATS) {
      const s = this.snap.seats?.[k]
      if (s && s.nick === nick) return k
    }
    return ''
  }

  mySeat() {
    if (!this.snap || !this.nick) return ''
    for (const k of SEATS) {
      const s = this.snap.seats?.[k]
      if (s && s.nick === this.nick && s.connected && !s.auto) return k
    }
    return ''
  }

  mySeatInfo() {
    const seat = this.mySeat()
    return seat ? this.snap?.seats?.[seat] || null : null
  }

  myOccupiedSeat() {
    if (!this.snap || !this.nick) return ''
    for (const k of SEATS) {
      const s = this.snap.seats?.[k]
      if (s && s.nick === this.nick) return k
    }
    return ''
  }

  /** 当前底部视角座位：自己上座就是自己；观众看跟随对象。 */
  viewSeat() {
    const mine = this.mySeat()
    if (mine) return mine
    if (this.hand.seat) return this.hand.seat
    if (this.match?.turn) return this.match.turn
    for (const k of SEATS) {
      if (this.snap?.seats?.[k]) return k
    }
    return 'a'
  }

  seatAt(seat) {
    return this.snap?.seats?.[seat] || null
  }

  phase() {
    return this.match?.phase || 'lobby'
  }

  isPlayer() {
    return !!this.mySeat()
  }

  isMyTurn() {
    return !!this.mySeat() && !!this.match && this.match.turn === this.mySeat() && !this.match.claiming
  }

  /** 我的手牌里能出牌（3n+2 张）。 */
  canDiscard() {
    return this.isMyTurn() && this.phase() === 'playing'
  }

  /** 当前是否有需要我应答的吃碰杠胡。 */
  canClaim() {
    return this.phase() === 'playing' && !!this.hand.claim
  }

  claimOptions() {
    const c = this.hand.claim
    return c && Array.isArray(c.options) ? c.options : []
  }

  selfOptions() {
    return Array.isArray(this.hand.options) ? this.hand.options : []
  }

  canWin() {
    return this.selfOptions().includes('win')
  }

  kongs() {
    return this.selfOptions()
      .filter((o) => o.startsWith('ankong:') || o.startsWith('addkong:'))
      .map((o) => ({ mode: o.split(':')[0], kind: Number(o.split(':')[1]) }))
  }

  remainingSeconds() {
    if (!this.match) return 0
    if (this.match.claiming && this.match.claim?.deadline) {
      return Math.max(0, (this.match.claim.deadline - this.serverNow()) / 1000)
    }
    if (!this.match.deadline) return 0
    return Math.max(0, (this.match.deadline - this.serverNow()) / 1000)
  }

  countdownSeconds() {
    if (!this.match?.countdownEnd) return 0
    return Math.max(0, (this.match.countdownEnd - this.serverNow()) / 1000)
  }

  bubbleFor(seat) {
    const b = this.bubbles[seat]
    if (!b) return null
    if (Date.now() - b.at > BUBBLE_MS) {
      delete this.bubbles[seat]
      return null
    }
    return b
  }

  // ============================================================
  // 操作
  // ============================================================

  sit(seat = '') {
    this.socket.send({ type: 'sit', seat })
  }

  stand() {
    this.socket.send({ type: 'stand' })
  }

  setReady(ready) {
    this.socket.send({ type: 'ready', ready: !!ready })
  }

  voteSpectator(allow) {
    this.socket.send({ type: 'vote_spectator', allow: !!allow })
  }

  toggleReady() {
    const seat = this.mySeat()
    if (!seat) {
      this.sit()
      return
    }
    const ready = !!this.snap?.seats?.[seat]?.ready
    this.setReady(!ready)
  }

  /** 打出一张牌。 */
  discard(tile) {
    if (!Number.isFinite(tile)) return
    this.socket.send({ type: 'discard', tile })
  }

  /** 应答别人打出的牌：pass/win/pong/kong/chow。 */
  claim(action, tiles) {
    const payload = { type: 'claim', action }
    if (Array.isArray(tiles) && tiles.length) payload.tiles = tiles
    this.socket.send(payload)
  }

  /** 自己回合的杠：mode=ankong|addkong。 */
  kong(mode, kind) {
    this.socket.send({ type: 'kong', mode, kind })
  }

  /** 自摸。 */
  win() {
    this.socket.send({ type: 'win' })
  }

  requestHint() {
    if (!this.canDiscard()) return
    this.socket.send({ type: 'hint' })
  }

  watch(seat) {
    // 服务端会校验 30 秒冷却并回发 hand；不要在本地先切换。
    this.socket.send({ type: 'watch', seat })
  }

  again() {
    this.resultDismissed = true
    if (!this.mySeat()) {
      this.sit()
      setTimeout(() => this.setReady(true), 120)
    } else {
      this.setReady(true)
    }
    this.onChange()
  }

  dismissResult() {
    this.resultDismissed = true
    this.onChange()
  }

  clearGift() {
    this.giftNotice = null
    this.onChange()
  }

  showResult() {
    this.resultDismissed = false
    this.onChange()
  }

  async fetchBoard() {
    if (!this.shell.token) return null
    try {
      const resp = await fetch(withBase(`/api/board?token=${encodeURIComponent(this.shell.token)}`), { cache: 'no-store' })
      if (!resp.ok) return null
      return await resp.json()
    } catch {
      return null
    }
  }

  showToast(text, ms = 1800) {
    this.toast = { text, until: Date.now() + ms }
    this.onChange()
  }

  step() {
    if (this.toast && this.toast.until < Date.now()) {
      this.toast = null
      this.onChange()
    }
  }
}

function emptyHand() {
  return {
    tiles: [],
    melds: [],
    seat: '',
    allowed: true,
    watching: false,
    auto: false,
    matchId: 0,
    phase: '',
    drawn: -1,
    claim: null,
    options: [],
    ting: null,
    waits: [],
  }
}

export function seatIndex(seat) {
  const i = SEATS.indexOf(seat)
  return i < 0 ? -1 : i
}
