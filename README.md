# 麻将（MahjongGame）

聊天室插件房里的四人麻将小游戏：Go 服务端权威结算 + Vite 原生 JS 前端。
玩法是**广东推倒胡简化版**（详见 [docs/RULES.md](./docs/RULES.md)），联机协议见 [docs/ONLINE.md](./docs/ONLINE.md)。

![牌桌](./docs/screenshot.png)

## 目录

```text
server/                 Go 服务（牌局权威、积分、桥接）
  rules/                纯规则：牌、和牌、番型、听牌、托管、经济
  config/               运行配置 + 验签公钥（integration.json 不入库）
  shell/                build / run / stop 脚本
web/                    Vite 前端（构建产物由 Go 直接托管）
  src/net/              聊天室外壳桥接 + WebSocket
  src/game/             牌桌 UI、牌面素材、音效
  public/tiles/ 34 张牌面 + 牌背 SVG（矢量图，见下）
tools/dev-token.mjs     本地造 JWT，方便四开调试
docs/                   规则与联机协议
```

## 本地运行

```bash
# 1) 前端
cd web && npm install && npm run dev     # http://127.0.0.1:5173

# 2) 服务端（另开一个终端）
cd server && go run . -addr :8091 -web ../web/dist \
  -pubkey ../.dev/plugin_jwt.pub.pem -integration-id intg_dev -room-id 7

# 3) 造四个身份，各开一个窗口
node tools/dev-token.mjs --nick 甲 --room 7 --aud intg_dev
```

`tools/dev-token.mjs` 第一次运行会生成 `.dev/plugin_jwt.key.pem` 与公钥；
把打印出的 `http://127.0.0.1:5173/?token=...` 分别用四个浏览器窗口打开，
四个昵称分别上坐并准备即可开局。

## 构建与发布

```bash
cd server && bash shell/build.sh   # 前端构建 + Linux 二进制（server/mahjong）
bash shell/run.sh                  # 后台运行，日志 shell/mahjong.log
bash shell/stop.sh
```

线上用 `server/config/integration.json`（含桥接密钥，不入库）接入真实房间，
把 `integration.example.json` 复制填写即可。

## 常用命令

```bash
cd server && go test ./...   # 规则 + 对局流程测试
cd web && npm run build      # 前端构建
cd web && node scripts/gen-tiles.mjs   # 生成早期占位牌面（现已改用 public/tiles 里的矢量牌面，勿覆盖）
```

## 一句设计说明

- **服务端权威**：牌墙、手牌、副露、轮次、读条、结算都在 Go 服务端；页面只拿自己的牌。
- **规则可测**：`server/rules` 不依赖网络与时间，和牌/番型/听牌/托管/经济都是纯函数，单测覆盖。
- **掉落即托管**：掉线座位保留到下局结束，系统按简易策略自动摸打，回来立刻接管。
