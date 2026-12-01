/**
 * 音效：麻将牌局大多用 WebAudio 合成音（碰/杠/胡/出牌/倒计时），
 * 只有聊天提示音和互动道具复用聊天室公开素材。
 */
const CDN = 'https://nichijou.cn/source/game/doudizhu/music/'

export const SFX = {
  // 复用聊天室现成素材的部分
  chat: 'https://nichijou.cn/source/music/ring1.mp3',
  paopao: `${CDN}paopao.mp3`,
  win: `${CDN}win.mp3`,
  lose: `${CDN}fail.mp3`,
  deal: `${CDN}fapai.mp3`,
  chupai: `${CDN}chupai.mp3`,
  time: `${CDN}time.mp3`,
  time2: `${CDN}time2.mp3`,
  // 互动道具贴图（与聊天室约定一致）
  propCDN: 'https://nichijou.cn/source/game/doudizhu/',
}

const clamp01 = (v) => (v < 0 ? 0 : v > 1 ? 1 : v)

/** 总线音量：集中一处调平衡。 */
export const BUS_VOLUME = {
  music: 0.3,
  voice: 0.9,
  ui: 0.9,
}

/**
 * 极简音频播放器：文件音（HTMLAudioElement）与合成音（WebAudio）两条路。
 * 麻将有大量短促交互音（摸牌、出牌、碰、杠），合成音好处是零下载、可区分音高。
 */
export class Audio {
  constructor() {
    this.ctx = null
    this.files = new Map()
    this.buses = { ...BUS_VOLUME }
    this.layers = { base: null, accent: null }
    this._primed = false
    try {
      this.muted = localStorage.getItem('mj_muted') === '1'
    } catch {
      this.muted = false
    }
  }

  setMuted(v) {
    this.muted = !!v
    if (this.muted) this.stopBgm({ fade: 0 })
    try {
      localStorage.setItem('mj_muted', this.muted ? '1' : '0')
    } catch {
      /* iframe 环境可能禁用 storage，忽略 */
    }
  }

  toggle() {
    this.setMuted(!this.muted)
    return this.muted
  }

  ensure() {
    if (this.ctx) return this.ctx
    const Ctx = window.AudioContext || window.webkitAudioContext
    if (!Ctx) return null
    try {
      const ctx = new Ctx()
      // 合成音总线：tone() 全部汇到 sfxGain → 限幅 → 输出，避免与语音叠加削顶。
      const limiter = ctx.createDynamicsCompressor()
      limiter.threshold.value = -8
      limiter.knee.value = 6
      limiter.ratio.value = 12
      limiter.attack.value = 0.003
      limiter.release.value = 0.18
      const sfxGain = ctx.createGain()
      sfxGain.gain.value = this.buses.ui
      sfxGain.connect(limiter)
      limiter.connect(ctx.destination)
      this.ctx = ctx
      this.sfxGain = sfxGain
      this.limiter = limiter
    } catch {
      this.ctx = null
    }
    return this.ctx
  }

  _el(url) {
    let el = this.files.get(url)
    if (!el) {
      el = new window.Audio(url)
      el.preload = 'auto'
      this.files.set(url, el)
    }
    return el
  }

  prime() {
    const ctx = this.ensure()
    if (ctx?.state === 'suspended') ctx.resume?.().catch(() => {})
    if (this.muted || this._primed) return
    this._primed = true
    try {
      const audio = this._el(SFX.deal)
      audio.muted = true
      audio
        .play()
        .then(() => {
          audio.pause()
          audio.currentTime = 0
          audio.muted = false
        })
        .catch(() => {
          audio.muted = false
        })
    } catch {
      /* ignore */
    }
  }

  preload(url) {
    return new Promise((resolve) => {
      const audio = this._el(url)
      if (audio.readyState >= 2) {
        resolve()
        return
      }
      let finished = false
      const finish = () => {
        if (finished) return
        finished = true
        audio.removeEventListener('loadeddata', finish)
        audio.removeEventListener('error', finish)
        resolve()
      }
      audio.addEventListener('loadeddata', finish, { once: true })
      audio.addEventListener('error', finish, { once: true })
      setTimeout(finish, 8000)
      audio.load()
    })
  }

  _rampVolume(el, to, ms = 240) {
    if (!el) return
    const target = clamp01(to)
    const from = Number.isFinite(el.volume) ? el.volume : 0
    if (el.__ramp) {
      clearInterval(el.__ramp)
      el.__ramp = null
    }
    if (ms <= 0 || Math.abs(from - target) < 0.004) {
      el.volume = target
      return
    }
    const steps = Math.max(1, Math.round(ms / 40))
    let i = 0
    el.__ramp = setInterval(() => {
      i += 1
      el.volume = clamp01(from + ((target - from) * i) / steps)
      if (i >= steps) {
        clearInterval(el.__ramp)
        el.__ramp = null
      }
    }, 40)
  }

  playBgm(url, opts = {}) {
    const { layer = 'base', volume = 1, loop = layer === 'base', fade = 260 } = opts
    if (this.muted || !url) return false
    const prev = this.layers[layer]
    if (prev && prev.url === url && !prev.el.paused) return true
    const el = this._el(url)
    const entry = { url, el, gain: clamp01(volume) }
    this.layers[layer] = entry
    el.loop = !!loop
    el.muted = false
    el.volume = 0
    try {
      el.pause()
      el.currentTime = 0
    } catch {
      /* ignore */
    }
    el.addEventListener(
      'ended',
      () => {
        if (this.layers[layer] === entry) this.layers[layer] = null
      },
      { once: true },
    )
    el.play().catch(() => {})
    this._rampVolume(el, clamp01(entry.gain * this.buses.music), fade)
    if (prev && prev.el !== el) this._rampVolume(prev.el, 0, fade)
    return true
  }

  stopBgm({ fade = 600 } = {}) {
    for (const name of ['base', 'accent']) {
      const layer = this.layers[name]
      if (!layer) continue
      this.layers[name] = null
      this._rampVolume(layer.el, 0, fade)
      setTimeout(() => {
        try {
          layer.el.pause()
          layer.el.currentTime = 0
        } catch {
          /* ignore */
        }
      }, fade + 60)
    }
  }

  bgmPlaying() {
    const layer = this.layers.base
    return !!(layer && !layer.el.paused && !layer.el.ended)
  }

  playFile(url, volume = 0.75, channel = 'voice') {
    if (this.muted || !url) return
    try {
      const el = this._el(url)
      el.muted = false
      el.pause()
      el.currentTime = 0
      el.volume = clamp01(volume * (this.buses[channel] ?? 1))
      el.play().catch(() => {})
    } catch {
      /* 浏览器拦截自动播放时静默忽略 */
    }
  }

  tone(freq, dur = 0.12, type = 'sine', gain = 0.06, delay = 0) {
    const ctx = this.ensure()
    if (!ctx || this.muted) return
    if (ctx.state === 'suspended') ctx.resume?.().catch(() => {})
    const t0 = ctx.currentTime + delay
    const osc = ctx.createOscillator()
    const g = ctx.createGain()
    osc.type = type
    osc.frequency.setValueAtTime(freq, t0)
    g.gain.setValueAtTime(0.0001, t0)
    g.gain.exponentialRampToValueAtTime(Math.max(0.0002, gain * this.buses.ui), t0 + 0.012)
    g.gain.exponentialRampToValueAtTime(0.0001, t0 + dur)
    osc.connect(g)
    g.connect(this.sfxGain || ctx.destination)
    osc.start(t0)
    osc.stop(t0 + dur + 0.02)
  }

  /** 一串音符：麻将的“碰/杠/胡”都靠这种短动机区分。 */
  motif(notes, gain = 0.05, type = 'triangle') {
    notes.forEach(([freq, at, dur], i) => {
      this.tone(freq, dur ?? 0.1, type, gain - i * 0.004, at)
    })
  }

  play(name) {
    if (this.muted) return
    switch (name) {
      case 'click':
        this.tone(620, 0.04, 'triangle', 0.025)
        break
      case 'select':
        this.tone(880, 0.045, 'triangle', 0.03)
        break
      case 'deal':
        this.playFile(SFX.deal, 0.5, 'ui')
        break
      case 'draw':
        this.tone(520, 0.05, 'sine', 0.035)
        this.tone(660, 0.04, 'sine', 0.02, 0.04)
        break
      case 'discard':
        this.tone(300, 0.07, 'square', 0.035)
        this.tone(210, 0.08, 'sine', 0.03, 0.03)
        break
      case 'chow':
        this.motif([[523, 0], [659, 0.07, 0.12]], 0.05)
        break
      case 'pong':
        this.motif([[523, 0], [659, 0.06], [784, 0.12, 0.16]], 0.055)
        break
      case 'kong':
        this.motif([[392, 0], [523, 0.06], [659, 0.12], [784, 0.18, 0.2]], 0.06)
        break
      case 'claim':
        this.tone(990, 0.05, 'square', 0.03)
        break
      case 'pass':
        this.tone(240, 0.1, 'sine', 0.03)
        break
      case 'turn':
        this.motif([[880, 0], [1100, 0.08, 0.1]], 0.04)
        break
      case 'win':
        this.playFile(SFX.win, 0.75, 'ui')
        this.motif([[659, 0], [784, 0.1], [988, 0.2], [1319, 0.3, 0.34]], 0.05)
        break
      case 'lose':
        this.playFile(SFX.lose, 0.7, 'ui')
        break
      case 'drawgame':
        this.motif([[523, 0], [466, 0.12, 0.2]], 0.045)
        break
      case 'tick':
        this.tone(1200, 0.035, 'square', 0.02)
        break
      case 'time':
        this.playFile(SFX.time2, 0.7)
        break
      case 'timeup':
        this.playFile(SFX.time, 0.7)
        break
      case 'chat':
        this.playFile(SFX.chat, 0.6, 'ui')
        break
      case 'prop':
        this.playFile(SFX.paopao, 0.6, 'ui')
        break
      default:
        break
    }
  }
}
