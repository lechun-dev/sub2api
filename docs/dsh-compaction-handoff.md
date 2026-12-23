# Sub2API · DSH 上下文压缩开发交接

更新：2026-12-23 ｜ 交接对象：接手 Sub2API 的 DSH / 开发者 ｜ 第三版：自适应压缩

> **接手第一步**：在 Sub2API 仓库根目录读 `README.md` 和工作区规则，执行 `git status -sb`、`git log -1 --oneline`、`git diff --stat`。检查未跟踪文件，尤其是 `recovery.go` 和测试。不要假设本地、远端 main、生产是同一版本。本文件不是发布授权。

## 1. 要解决什么

DSH 指 DeepSeek Harness。一次用户提问可能引出数十次工具调用，每次都重新发送历史。目标是减少**网关发往上游**的大请求体，同时确保客户端能恢复任务、不重复执行工具、不泄漏思考内容。不是给 HTTP 请求加 gzip，也不是在网关独立维护一份对话历史。

旧版有两个误判：把客户端发行版本当能力证明；把所有以 `tool_result` 结尾的请求都视为工具未完成。实际上一组工具调用的结果可能已经全部返回，只是模型尚未给出最终答案。这通常就是长任务最频繁的请求。

<!-- internal:start -->
### 本次接手基线（历史快照，后续须回读）

- 交接时基线 `main@49c3f845`（GitLab !4，流水线 18780，生产作业 87827），**该版本是第二版，不含第三版**。第三版在既有分支 `liqun/dsh-request-compaction-threshold` 工作区，交接时未合并、未发布。不要只拉基线就开始改。若换机器，先确认这批改动已通过授权的 Git 流程同步；下载本文不包含源代码。
- 2026-12-23 10:22:23 起的一次后台累计快照：增强、组内全部用户、8 MiB、16%、2 MiB；86 次超阈值，70 次版本拦截、14 次末条工具结果、2 次末条不安全，0 次触发。不是 86 个用户。使用记录另见 0.2.0-rc.2；旧统计不能证明 70 次都是这个版本，也不能推算第三版的真实命中率。
- 配置存在已有设置项 `dsh_compaction_group_<groupID>`；Redis `dsh:stats:<groupID>` 为聚合统计，`dsh:v2:…` 为临时票据，前缀 v2 是存储协议，不代表功能版本。无数据库迁移。
- 本轮验证：第 5 节所列 Go 七个包单测、DSH 竞态检测、前端 32 项相关测试、国际化检查、ESLint、类型检查及会话存档检查通过。五版本真实 CLI 回放 35/35 通过。未验证第三版生产命中率、节省量和摘要质量。
- 发布源为 GitLab 的 `gitlab` 远端，不是 GitHub 镜像。仅在另获授权后，核对合并 SHA、相对上次生产的完整变更范围及回滚版本，等待前后端校验和镜像构建成功，再使用同一 SHA 的 `deploy:openclaw`。对照生产部署记录、实际镜像和 `/health` JSON；首页 200 或鉴权 401 均不证明发生了压缩。
<!-- internal:end -->

## 2. 第三版的行为

管理后台 → 分组管理 → DeepSeek 分组 → DSH 配置。沿用已有配置，不需要新增开关。

| 模式 | 行为 |
|---|---|
| `off` 不限 | 网关不干预；客户端仍可自行压缩。新分组默认此模式。 |
| `shadow` 仅观察 | 与增强共用判定，只写汇总；不发溢出、不消费票据、不模拟冷却。 |
| `enhanced` 增强 | 先判断能否安全恢复，再选增强引用或原生摘要。**不按版本号拒绝**。 |
| `overflow` 原生紧急压缩 | 旧的显式策略，不等于增强模式内部降级。还覆盖 Chat Completions，部分客户端可能不能恢复；不要为提高命中率自动切换。 |

默认阈值 8 MiB，**严格大于**才触发。阈值按请求体字节计算。引用预算为 `min(messages JSON 字节数 × 比例, max_retain_kb × 1024)`，默认 16%、2048 KiB。**不是 Token 比例，也不是还原原始消息数组**。整轮计入，实际引用可能更少或为零。既有已保存配置不被默认值覆盖。

### 决策顺序

1. 先看 DeepSeek 分组、用户范围、DSH 客户端前缀、原生 Anthropic 流式 Messages、`deepseek-flash` 和有效会话标识。增强不扩展到其他模型、Chat 或非流式路径。摘要标志请求不能再次触发。版本用于分布展示，不作许可判断；既有票据仍按客户端标识隔离。
2. 检查请求格式、相邻角色、工具调用与结果。结果须在同一组内按 ID 一一对应，允许并行和结果乱序。缺失、重复、错配、未知块、图片等不符合安全规则时**原样转发**，不能用原生兜底掩盖错误。末条只有工具结果时至少需要 5 条消息；普通请求至少 3 条。
3. **可增强**：末条是可识别的用户文本，前面有完整问答可保留，预算允许。只引用可见内容，排除思考与签名。摘要请求校验历史原始指纹或默认裁剪指纹，成功后仅发送旧历史和摘要指令给上游，响应结束前追加历史引用文本块。校验不一致则不改摘要，记 `skipped_mismatch`。
4. **直接转原生**：`Plan.Native` 为 `tool`（末尾配对完成）、`budget`（最近完整轮超过预算）、`range`（无可引用整轮或末条附带可识别的运行时提醒）。不截取历史、不注入引用。原生压缩由 DSH 自行确定边界，可能损失近期措辞。
5. Redis 不可用、响应已经开始、已有票据或处于冷却期时不再强制溢出。可识别的请求结构不是客户端必能自动恢复的保证；新协议仍须回放。

## 3. 协议状态机与维护红线

| 阶段 | 网关行为 | 必须验证 |
|---|---|---|
| 超阈值普通请求 | 成功建立隔离票据后返回 HTTP 400、`context_window_exceeded`，让 DSH 自行发起摘要 | 不把被拒绝的大请求再发给模型；无票不发强制溢出。 |
| 摘要请求 | 同会话带 `x-deepseek-harness-compact: 1`。只有增强计划才调用 `Split` 进行历史校验和切分 | 摘要体可能比原请求更大，不准二次拦截。无票、历史不匹配、直接原生路径不应修改正文。 |
| 摘要返回 | 增强路径在合法 `end_turn` 前追加独立文本块，保留原有 SSE 顺序和 usage | 空摘要、截断、错序或错误流不能伪装成功。客户端断开不能当完成。 |
| 文本重试 | 单条 user，包含摘要和原用户文本；增强还校验引用指纹 | 仅忽略已知的尾部运行时提醒，不能靠字符串包含关系确认。 |
| 工具重试 | 三条消息：user 摘要 → assistant 调用 → user 结果 | 核对最后一组调用与结果的完整指纹或已知裁剪指纹，不只看工具名或 ID。后续轮次不得补记。 |

- 原生工具路径中，**原问题可能已经进入摘要输入，当前工具对则由客户端保留**。不要要求重试必须再次出现原问题，更不能把历史调用重新执行一遍。
- 工具输出默认裁剪按 Unicode 码点处理：超过 8192 时保留前 4096、后 1024 和固定中间标识。客户端裁剪算法变化时应先增加回放，不可降低匹配强度。
- 临时票据按组、用户、密钥、模型、会话和客户端隔离；创建用 SET NX，阶段推进用原子比较更新。冷却约 10 分钟，状态推进会续期。不要自动清空票据、绕过并发保护或重复发溢出。
- 只存边界、指纹、状态与汇总，不把请求体、工具输出、思考原文、签名、真实会话标识或完整 UA 写入本功能统计或日志。不得用员工对话做开发样本。

## 4. 代码导航

下表以仓库根目录为起点。后端路径省略 `backend/internal/`。

| 要改什么 | 先看哪里 |
|---|---|
| 配置、用户范围、默认值 | `service/dsh_request_compaction.go`，`handler/admin/group_dsh.go`，`server/routes/admin.go` |
| 触发、票据、冷却、摘要与确认 | `service/dsh_compaction_runtime.go`：`beginDSH`、`finish`；`service/dsh_coverage.go`：覆盖及分布 |
| 版本统计、增强切分 | `pkg/dsh/client.go`，`pkg/dsh/tail.go`：`Analyze`、`Split`、`MatchesRetry`。`Prepare` 只返回可引用计划，不能替代 `Analyze` 做触发判断。 |
| 安全工具链、原生恢复 | `pkg/dsh/turns.go`、`pkg/dsh/recovery.go`：`validatePairs`、`pairedResults`、`MatchesToolRetry` |
| 流式注入及转发 | `pkg/dsh/stream.go`，`service/openai_gateway_messages.go`、`service/openai_gateway_messages_anthropic_native.go` |
| 溢出格式、Chat 边界 | `handler/dsh_request_compaction.go`，`handler/openai_gateway_handler.go`、`handler/openai_chat_completions.go` |
| 分组页面、接口和文案 | `frontend/src/components/admin/group/GroupDSHModal.vue`，`frontend/src/api/admin/groups.ts`，`frontend/src/i18n/locales/{zh,en}/admin/overview.ts` |
| 回归测试 | `pkg/dsh/*_test.go`，`service/dsh_compaction_runtime_test.go`，`handler/dsh_compaction_replay_test.go`，`frontend/src/components/admin/group/__tests__/GroupDSHModal.spec.ts` |

如果需要从 DSH 客户端侧验证，另查其 `compaction-basic` 模块中的 `selectCompactableRange`、`context-overflow` 分支及 `llm-deepseek` 请求序列化。普通自动压缩与溢出恢复不是同一路径；本次修改位于 Sub2API，不要求员工修改客户端。

## 5. 本地验证

### 常规回归

从仓库根目录执行。Go 版本以 `backend/go.mod` 为准，前端使用项目约定的 pnpm。

```bash
set -e
git diff --check
bash .github/scripts/check-conversation-archive.sh
(
  cd backend || exit 1
  go test -tags unit ./internal/pkg/dsh ./internal/service ./internal/handler \
    ./internal/handler/admin ./internal/server ./internal/server/routes ./cmd/server -count=1
  go test -race ./internal/pkg/dsh -count=1
)
(
  cd frontend || exit 1
  pnpm exec vitest run src/components/admin/group/__tests__/GroupDSHModal.spec.ts \
    src/views/admin/__tests__/GroupsView*.spec.ts
  pnpm exec eslint src/components/admin/group/GroupDSHModal.vue \
    src/components/admin/group/__tests__/GroupDSHModal.spec.ts \
    src/i18n/locales/{zh,en}/admin/overview.ts
  pnpm run check:i18n
  pnpm run typecheck
)
```

### 真实 CLI 回放：不能把 SKIP 当成功

本轮使用 Node 24.22.3，五个 npm 客户端版本 × 七种场景全部通过。真实 headless CLI + 隔离 HOME + 本机模拟模型与虚拟工具，不调用生产模型。不等于桌面端所有插件、真实业务质量或线上节省已验证。

```bash
# 在仓库根目录运行；使用受支持的 Node，安装到独立临时目录，不改项目依赖。
set -euo pipefail
node -v
work="$(mktemp -d)"
cd backend
go test -c -tags unit -o "$work/handler.test" ./internal/handler
for v in 0.2.0-rc.2 0.2.1-rc.5 0.3.0-rc.2 0.3.0-rc.3 0.3.0-rc.4; do
  npm install --prefix "$work/$v" --no-save --ignore-scripts \
    --legacy-peer-deps=false --no-audit --no-fund "@deepseek-ai/dsh@$v"
  cli="$work/$v/node_modules/@deepseek-ai/dsh/lib/bin.js"
  test -f "$cli"
  DSH_POC_VERSION="$v" DSH_POC_CLI="$cli" \
    "$work/handler.test" -test.run '^TestDSHTailReplay$' -test.v | tee "$work/$v.log"
  for scenario in unlimited overflow with_plain with_tail with_tools tool_boundary over_budget; do
    grep -Fq -- "PASS: TestDSHTailReplay/$scenario (" "$work/$v.log" || {
      printf '未确认通过：%s / %s\n' "$v" "$scenario" >&2
      exit 1
    }
  done
done
printf '回放完成，请仅清理本次临时目录：%s\n' "$work"
```

每个版本应有七个子测试 PASS：`unlimited` 不限、`overflow` 原生、`with_plain` 纯文本、`with_tail` 思考块、`with_tools` 已完成的工具轮、`tool_boundary` 工具结果边界、`over_budget` 整轮超预算。回放阈值为 1 MiB，仅为合成测试；不是生产配置。若安装缺少 peer 依赖，检查 npm 参数；原生扩展加载失败，检查 Node 版本、架构及来源，不能删测试断言。回放测试模拟协议，网关票据流程由服务层测试另行覆盖。

## 6. 上线后怎么验收

**默认只读**。已有增强配置会随版本生效；不要擅自改成全员、降低阈值或清空统计。若获准灰度，先记录同一分组、同一模式、相同用户范围的基线，观察一个完整工作时段，再对比增量。策略缓存约 5 秒；累计统计包含历史配置，30 天无更新才到期。

| 现象 | 排查顺序 |
|---|---|
| 超阈值增加但无触发 | 确认不是仅观察；核对模式、用户、模型、协议、会话头、是否在冷却、工具是否配对及 Redis。旧 `skip_version` 只作历史展示；若仍新增，查是否有旧实例。 |
| 触发多但摘要少 | 查客户端是否识别溢出、是否发回带标记的摘要、是否切换了会话或模型、是否发生超时。不要以为返回 400 就压缩成功。 |
| 摘要多但确认少 | 区分单条文本和三条工具重试，检查指纹、裁剪、附加提醒与客户端中断；不要把未确认一律算失败。 |
| 命中率高但流量没降 | 看摘要代价、重试以及后续多轮出站体积；不能把请求体当公网账单。 |
| 用户遇到反复 400、任务中断或工具重复执行 | 先停止扩大范围。经授权将对应分组切到仅观察或不限，必要时按既有流程回滚。不要删除用户会话或批量清 Redis。 |

**指标口径**（用两个时间点的差值，时间窗边界可能有在途请求）：

- 覆盖以 `enhanced_` 或 `shadow_` 区分。可压缩覆盖率 = `(eligible + native) / large`；`native` 由 `native_tool`、`native_budget`、`native_range` 组成。每次只计首个跳过原因；工具与思考属于可重叠特征。版本细分有数量上限，超出或无法解析归“其他”。
- `triggered_enhanced` 是最初选择增强，`triggered_fallback` 是一开始就选原生。`fallback` 是原生摘要完成数，还包含历史不匹配后转原生。三者不能直接相加。`confirmed_enhanced` 与 `confirmed_fallback` 分别表示已验证的重试。独立 overflow 策略不算增强降级。
- 确认率 = `confirmed / triggered`。分母为零时不计算；同一观察期不要混用不同模式。关闭统计时不会跟踪重试确认，不能据此判定压缩失败。当轮净减少估算 = `before_bytes − summary_bytes − retry_bytes`，只算确认成功的请求，允许为负；不含后续轮次、失败尝试和协议开销。评估目标是后续总出站量下降，不是只追触发次数。

## 7. 下一次给 DSH 的提示词

> 请先读 `docs/dsh-compaction-handoff.md`，确认当前代码含 `MatchesToolRetry`、`native_tool` 和 `tool_boundary`。按我本次提出的问题，先复现再修改。不要恢复版本白名单；新协议先补本机真实 CLI 回放，再改判定。保留用户范围、完整工具配对、历史指纹、冷却和只观察语义。报告改了什么、实测与跳过项、风险和回滚办法。未明确授权不要合并、发布或改线上配置。
