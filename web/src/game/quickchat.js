/**
 * 快捷语音：点自己的头像弹出（音频素材复用聊天室公开的语音包），点一项就发出该语音 + 对应聊天文案。
 * 服务端（server/hub.go 的 quickVoiceText）持有同一份 key → 文案映射，
 * 文案由服务端随语音一起广播，客户端不再靠聊天内容命中。
 */
const CDN = 'https://nichijou.cn/source/game/doudizhu/music/'

export const QUICK_VOICE = {
  benle: `${CDN}benle.mp3`,
  dadehao: `${CDN}dadehao.mp3`,
  kuidian: `${CDN}kuidian.mp3`,
  MMorGG: `${CDN}MMorGG.mp3`,
  pixie: `${CDN}pixie.mp3`,
  yanpai: `${CDN}yanpai.mp3`,
  dontGo: `${CDN}dontGo.mp3`,
}

/**
 * 菜单项：text 是按钮上的短标题，label 是完整文案（做 title/无障碍提示）。
 * 完整文案以服务端 server/hub.go 的 quickVoiceText 为准。
 */
export const VOICE_ITEMS = [
  { id: 'benle', text: '崩了', label: '心态崩了呀' },
  { id: 'dadehao', text: '打得好', label: '你的牌打得挺好的呀' },
  { id: 'kuidian', text: '快点', label: '快点呀，都等到我花都谢了' },
  { id: 'MMorGG', text: '你是？', label: '你是MM还是GG呀' },
  { id: 'pixie', text: '擦皮鞋', label: '给我擦皮鞋' },
  { id: 'yanpai', text: '验牌', label: '我要验牌' },
  { id: 'dontGo', text: '不要走', label: '不要走，决战到天亮' },
]
