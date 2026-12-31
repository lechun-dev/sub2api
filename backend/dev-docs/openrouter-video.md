# OpenRouter 视频：管理页面与 CLI

sub2api 有两套 OpenRouter 视频入口：

- **视频页面**：`/openrouter-video`（旧 `/admin/openrouter-video` 保留跳转；登录用户在侧栏“OpenRouter 视频”可见）
- **CLI**：`backend/scripts/sub2api-video`，面向 AI agent 和脚本

两者都走网关的 `/v1/videos`、`/v1/videos/{id}`、`/v1/videos/{id}/content` 接口，使用**绑定 openrouter 分组的 sub2api API Key**，因此额度、限流、用量记录和实际 `usage.cost` 都记在那把 key 名下。管理页面会在打开时自动取当前登录用户名下的 group 4 active key，不需要手动填写；CLI 仍通过 `SUB2API_API_KEY` 传入。

## 前置条件

1. CLI 需要在 sub2api 后台的 API 密钥页面创建一把 key，分组选 **openrouter（group 4）**；管理页面会自动使用当前登录用户已有的 key，没有时点页面上的“一键创建 group 4 Key”。
2. 该 group 的 `allow_image_generation` 需要为 true（视频创建和生图共用此门禁）；OpenRouter 组当前已打开。
3. 某些模型要求 OpenRouter 账号开启 **provisional providers**（例如 MiniMax 的三个模型），否则 `/v1/videos/models` 不会返回它们。

## CLI

脚本只用 Python 3 标准库，兼容 Python 3.6+，不需要安装依赖：

```bash
export SUB2API_BASE_URL="https://你的-sub2api-域名"   # 只填 origin，不要带 /v1
export SUB2API_API_KEY="sk-..."

./backend/scripts/sub2api-video models
./backend/scripts/sub2api-video models --full
```

### 一步生成并下载

```bash
./backend/scripts/sub2api-video generate \
  --model meta/muse-video-2 \
  --prompt "一只小猫在草地上奔跑，电影感" \
  --resolution 720p \
  --duration 4 \
  --aspect-ratio 16:9 \
  --out ./muse.mp4
```

stdout 输出最终 JSON（包含 `status`、`usage.cost`、`output.path`、`output.bytes` 等）；进度日志走 stderr，适合 AI 直接解析。

### 分步操作

```bash
./backend/scripts/sub2api-video create --model meta/muse-video-2 --prompt "..." --resolution 720p --duration 4
./backend/scripts/sub2api-video status gen-vid-...
./backend/scripts/sub2api-video wait gen-vid-... --out ./muse.mp4
./backend/scripts/sub2api-video download gen-vid-... --out ./muse.mp4
```

`wait` 默认每 5 秒轮询、最多等 30 分钟；可用 `--poll-interval`、`--timeout` 调整。`generate` 内部就是 `create` + `wait` + `download`。

### 高级参数

`--params-json` 或 `--params-file` 传一个 JSON 对象，会与基础参数合并；表单/命令行里的 `model`、`prompt`、`resolution`、`duration`、`aspect_ratio` 优先。例如：

```bash
./backend/scripts/sub2api-video generate \
  --model meta/muse-video-2 --prompt "..." \
  --params-json '{"generate_audio": false}'
```

### 认证参数

也可以不用环境变量：

```bash
./backend/scripts/sub2api-video --base-url https://... --api-key sk-... models
./backend/scripts/sub2api-video --base-url https://... --api-key-file ~/.config/sub2api-video.key models
```

脚本不会打印 key。`--json` 可显式传入（所有成功命令默认就是 JSON 输出）。

### 退出码

- `0`：成功；`completed` 的视频已下载（若指定了 `--out` 或使用 `generate`）
- `1`：网关/网络错误、超时，或任务状态为 `failed` / `cancelled` / `expired`

## 管理页面

打开 `/openrouter-video`：

1. 页面自动读取当前登录用户名下绑定 group 4 的 active API Key 并加载模型；有多把时可下拉选择。普通用户没有 key 时按页面提示联系管理员；管理员可直接点“一键创建 group 4 Key”，创建后立即使用并加载模型，不需要手动粘贴 key。
2. 从 `/v1/videos/models` 的模型目录里选模型，填提示词；分辨率、时长、画幅选项会按模型支持的能力联动，显示模型的 `pricing_skus`。
3. 可选填高级 JSON 参数；提交后每 5 秒自动轮询，完成后加载视频预览并允许下载。
4. 页面显示完成后的 `usage.cost`，这就是 OpenRouter 的最终结算费用。

提交会实际产生 OpenRouter 视频费用。页面没有绕过网关鉴权的后门，也不会自动扣费或重试。

## 当前账号说明

OpenRouter 公开视频目录有 37 个模型，但当前账号的 key 直连只看到 34 个——三个 MiniMax（`minimax/hailuo-2.3`、`minimax/hailuo-3`、`minimax/hailuo-3-max`）的 provider 是 Provisional，需要在 OpenRouter 账号的隐私设置中允许 provisional providers 才会返回。sub2api 不做额外过滤。

## API Key 权限

普通用户的 API 密钥页面为只读：可查看、复制和使用自己的 Key，不能创建、编辑、删除或改分组；这些操作仅管理员可以。视频页会自动读取当前登录用户名下的 group 4 active Key，普通用户没有 Key 时请联系管理员。
