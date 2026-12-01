# 联机接入与协议

本文记录麻将的服务端/前端协议、聊天室桥接与本地联调方式。规则口径见 [RULES.md](./RULES.md)。

## 1. 架构

```text
聊天室外壳（iframe / 新标签页）
        │ postMessage: READY / INIT / TOKEN / ROOM_STATE
        ▼
游戏页面（Vite 构建，Go 静态托管）
        │ WebSocket /ws?token=JWT
        ▼
游戏服务（Go，服务端权威）
        │ 桥接 WebSocket（nichijouSDK）
        ▼
聊天室服务端（插件房）
```

- 游戏服务是**牌局权威**：牌墙、手牌、副露、轮次、计时、吃碰杠胡判定、结算都在服务端。
- 页面只保存快照、渲染 UI、发送操作；不会拿到其他玩家的手牌（观众看牌除外）。
- 观众由服务端单独下发 `hand`，只给被跟随座位的那一家。

## 2. 身份与配置

- `server/config/integration.json`：从聊天室管理端复制的接入配置（不入库）；模板见 `integration.example.json`。
- `server/config/plugin_config.json`：本服务运行参数（端口 8091、页面目录、计时、积分、存档目录）。
- `server/config/plugin_jwt.pub.pem`：聊天室验签公钥。本地联调用 `tools/dev-token.mjs` 生成的 `.dev/plugin_jwt.pub.pem`。
- JWT 校验 `aud`、`room`、过期时间；昵称即账号 ID。
- 同一昵称重复连接：新连接顶替旧连接。
- 缺少桥接参数时服务仍可启动，但只提供静态页面（用于纯前端调试）。

## 3. 游戏 WebSocket

连接：`/ws?token=<JWT>`。

### 3.1 下行

#### welcome（只发给本连接）

```json
{
  "type": "welcome",
  "nick": "alice",
  "avatar": "https://...",
  "frame": "https://...",
  "roleId": 1,
  "roomId": 7,
  "admin": false,
  "points": 100,
  "allowSpectatorHands": true,
  "seatCount": 4,
  "serverNow": 1730000000000
}
```

#### state（全房间快照，广播）

```json
{
  "type": "state",
  "serverNow": 1730000000000,
  "seated": 4,
  "watchers": 0,
  "closed": false,
  "allowVotes": { "a": true, "b": true, "c": true, "d": true },
  "seats": {
    "a": {
      "seat": "a", "nick": "alice", "avatar": "", "frame": "", "roleId": 1,
      "points": 100, "ready": true, "connected": true, "auto": false,
      "dealer": true, "turn": true, "tileCount": 14,
      "melds": [{ "type": "pong", "kind": 0, "tiles": [0, 1, 2], "from": "d" }],
      "discards": [4, 5, 6]
    },
    "b": null,
    "c": { "...": "同上" },
    "d": { "...": "同上" }
  },
  "match": {
    "id": 7,
    "phase": "playing",
    "turn": "a",
    "dealer": "a",
    "round": 0,
    "countdownEnd": 0,
    "deadline": 1730000015000,
    "wallLeft": 68,
    "claiming": false,
    "claim": null,
    "lastDiscard": { "tile": 12, "seat": "d" },
    "drawn": 12,
    "afterKong": false,
    "result": null,
    "serverNow": 1730000000000
  },
  "settings": {
    "allowSpectatorHands": true,
    "baseScore": 2,
    "countdownSeconds": 3,
    "claimSeconds": 8,
    "turnSeconds": 15,
    "seatCount": 4
  }
}
```

- `melds[].type`：`pong` 碰、`kong` 明杠、`addkong` 加杠、`ankong` 暗杠、`chow` 吃。
- `claim` 非空表示正在等某些人应答：

```json
{ "tile": 12, "seat": "d", "kind": "discard", "waiting": ["a", "b"], "deadline": 1730000008000 }
```

- `phase`：`countdown` | `playing` | `over`。

#### hand（私有手牌 + 可行动作，只发给本连接）

```json
{
  "type": "hand",
  "matchId": 7,
  "phase": "playing",
  "seat": "a",
  "tiles": [0, 4, 9, 13, 18, 22, 27, 31, 35, 40, 44, 49, 53, 57],
  "melds": [],
  "allowed": true,
  "watching": false,
  "auto": false,
  "drawn": 57,
  "options": ["win", "ankong:0", "addkong:9"],
  "claim": {
    "tile": 12, "from": "d", "kind": "discard",
    "options": ["win", "pong", "chow"],
    "chows": [[10, 11]],
    "deadline": 1730000008000
  },
  "ting": { "4": [5, 8] },
  "waits": [3, 6]
}
```

- `drawn`：刚摸到、还没打出的牌（-1 表示没有）。
- `options`：自己回合的特殊动作，`win` 自摸、`ankong:<kind>` 暗杠、`addkong:<kind>` 加杠。
- `claim`：需要应答时才有，`options` 为 `win` / `kong` / `pong` / `chow`，`chows` 是吃牌可选手牌组合。
- `ting`：3n+2 张时，每种可打的牌对应的听牌种类；`waits`：已经听牌时的等待种类。
- 观众视角：`watching: true`，`tiles` 是被跟随座位的牌；房间关闭观众看牌时 `allowed: false`。

#### 其他下行

| type | 说明 |
| --- | --- |
| `hint` | `{ "tile": 21, "waits": [5, 8] }` 出牌建议 |
| `chat` / `emotion` | 聊天室桥接过来的消息，同时更新气泡 |
| `voice` | `{ "nick", "key", "text" }` 快捷语音 |
| `prop` | `{ "from", "to", "kind", "fromSeat", "toSeat" }` 互动道具 |
| `gift` | `{ "amount", "reason", "points" }` 积分赠送 |
| `error` | `{ "message": "..." }` 操作被拒绝 |

### 3.2 上行

| type | 字段 | 说明 |
| --- | --- | --- |
| `sit` | `seat`（可空） | 上坐，空则随机空位 |
| `stand` | | 离座（对局中转为托管） |
| `ready` | `ready` | 准备 / 取消准备 |
| `vote_spectator` | `allow` | 投票是否允许观众看牌 |
| `discard` | `tile` | 打出一张牌（牌 id） |
| `claim` | `action`, `tiles` | 应答：`pass` / `win` / `kong` / `pong` / `chow` |
| `kong` | `mode`, `kind` | 自己回合的杠：`ankong` / `addkong` |
| `win` | | 自摸 |
| `hint` | | 请求出牌建议 |
| `watch` | `seat` | 观众切换跟随对象（30 秒冷却） |
| `prop` | `to`, `kind` | 互动道具：`rose` / `tomato` / `water` / `slipper` |
| `quick_voice` | `key` | 快捷语音 key |

## 4. HTTP 接口

| 路径 | 说明 |
| --- | --- |
| `GET /ws?token=` | 游戏 WebSocket |
| `GET /api/me?token=` | 当前身份与积分 |
| `GET /api/board?token=` | 积分排行榜 |
| `GET /api/avatar?url=&token=` | 头像代理（只放行见过的头像地址） |
| `GET /exchange` | 模板 B 的票据兑换（nichijouSDK） |
| `GET /healthz` | 健康检查 |

## 5. 本地四开联调

```bash
# 终端 1：前端
cd web && npm run dev

# 终端 2：造密钥 + 身份（第一次会生成 .dev/plugin_jwt.*.pem）
node tools/dev-token.mjs --nick 甲 --room 7 --aud intg_dev

# 终端 3：服务端（用同一把公钥）
cd server && go run . -addr :8091 -web ../web/dist \
  -pubkey ../.dev/plugin_jwt.pub.pem -integration-id intg_dev -room-id 7
```

把打印出的 `http://127.0.0.1:5173/?token=...` 用四个窗口打开（换昵称重跑脚本），
四个窗口都点「上坐」「准备」即可开局。页面只在 localhost 接受 `?token=`。

本地单机验证牌局流程（无需浏览器）：

```bash
cd server && go test ./...           # 含四人自动对局 8 局的一致性测试
```

## 6. 上线检查清单

1. `server/config/integration.json` 填真实房间号 / 接入方 / 桥接密钥。
2. `server/config/plugin_config.json` 的 `addr`（默认 `:8091`）与页面挂载路径对得上。
3. `bash server/shell/build.sh` 交叉编译 Linux 二进制，`run.sh` 启动。
4. 聊天室管理端把房间地址指到本服务的 `/`（或 iframe 地址）。
5. `curl -s http://<host>:8091/healthz` 返回 `{"ok":true}`。
