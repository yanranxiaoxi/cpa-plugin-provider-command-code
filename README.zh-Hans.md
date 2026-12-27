[English](./README.md) | [简体中文](#)

# Command Code Provider

[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)（CPA）v8 原生插件，通过 API Key 接入
[Command Code Provider API](https://commandcode.ai/docs/provider)，支持 GOAT、Pro、Max、Team 套餐和按量付费。

> [!IMPORTANT]
> 不支持 $1 的 **Go** 套餐。Command Code [只允许在其官方客户端中使用该套餐](https://commandcode.ai/docs/plans/go#command-code-only)，
> 本插件不会绕过这一限制。

本项目为非官方插件，与 Command Code 无隶属关系。

## 特性

| | |
|---|---|
| **完整模型目录** | 从官方目录读取 Claude、GPT、Gemini 和开放模型，没有内置名单 |
| **按模型选择端点** | 使用各模型支持的端点，客户端协议不同时自动转换 |
| **额度** | 显示 5 小时和每周窗口、本月剩余额度，以及已购与赠送余额 |
| **推理档位** | 正确传递推理强度，包括新款 Claude 模型的 effort 档位 |

## 快速开始

需要支持插件的 CPA v8 及其管理面板 CPAMC。

### 1. 安装

在 CPA 配置中加入插件源，然后在插件商店安装并启用 `provider-command-code`：

```yaml
plugins:
  enabled: true
  store-sources:
    - https://cpa.registry.soraharu.com/registry.json
```

<details>
<summary>手动安装</summary>

从 [Releases](https://gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-command-code/-/releases) 下载对应平台的安装包，将动态库放入相应的插件目录，例如
`plugins/linux/amd64/provider-command-code.so`（macOS 为 `.dylib`，Windows 为 `.dll`）。合并以下配置并重启 CPA：

```yaml
plugins:
  enabled: true
  configs:
    provider-command-code:
      enabled: true
```

</details>

| 通道 | 平台 | 插件源 |
|---|---|---|
| 正式版 | Linux、macOS 12+、Windows，amd64 与 arm64 | `https://cpa.registry.soraharu.com/registry.json` |
| Nightly | Linux amd64 | `https://cpa.registry.soraharu.com/nightly/registry.json` |

两个通道请二选一。Linux 包需要 glibc 2.17 及以上，不支持 Alpine 等 musl 系统。

### 2. 接入账号

非安全连接仅在页底提示风险，不会禁止填写。打开 CPAMC → **OAuth 登录 → Command Code**。请在 5 分钟内任选一种方式：

- **浏览器授权**：填写 CPA 管理密钥，保持接入页打开。本机共享回环网络时自动接收；Docker 可选“改用回调链接授权”。远程地址默认使用回填，不监听公网端口。
- **回填步骤**：点击官网授权链接并确认。如果跳转到 127.0.0.1:5959，即使连接失败，也请复制地址栏完整链接，回到本插件接入页粘贴并确认。不要粘贴到 CPAMC 通用 OAuth 框。若官网不返回可复制的链接，请取消并改用已有密钥。
- **安全**：链接可能含长期 API Key。只用可信设备和 HTTPS，确保本机回调端口未被其他程序占用。不要分享链接或截图；完成后清理剪贴板和浏览器历史。页面在本地解析链接，不访问该地址，只将必要字段提交给 CPA。回填状态只用于关联本次操作，不证明密钥由本次授权签发。
- **已有 API Key**：直接填写 [Studio 密钥](https://commandcode.ai/settings/keys)。两种方式使用同样的账号校验和密钥存储，不产生可续期令牌，不改变套餐权限，旧账号无需迁移。

接入页需要填写 CPA 管理密钥明文，因为配置文件中只保存了 bcrypt 密文。

如需使用「复制链接」，或 CPAMC 与 CPA 不在同一地址，请设置环境变量 `CPA_ORIGIN`，例如 `https://cpa.example.org`。
反向代理需转发 `/v0/resource/plugins/` 和 `/v8/management/`。修改环境变量后请重启 CPA。

账号类型为 `command-code`。

### 3. 确认结果

账号会出现在**认证文件**中，可在此查看模型、设置别名和排除规则。在**额度管理**中刷新即可查看余额。

## 模型

- 官方目录是公开的，不按套餐筛选。套餐不包含的模型，Command Code 会拒绝请求。
- 模型支持 Chat Completions、Responses 或 Anthropic Messages 时直通，否则使用 CPA 自带的转换器转换请求和响应。例如 Claude 模型只支持 Messages。
- 推理档位和图片输入能力由公开的 [models.dev](https://models.dev) 目录补充，该请求不携带任何凭据。目录未描述的模型，推理设置会原样传递。
- Provider API 只接受文本和图片。不注册决策模型和生图模型。
- 插件为每个对话发送一个哈希后的会话 ID，这是 Command Code 的要求。

## 额度

- 各模型共用套餐额度，但各有自己的月度上限。窗口显示有余量，不代表每个模型都可用。
- 5 小时或每周窗口用尽时，冷却该凭据直到重置；单个模型的限制不会影响整个凭据。

> [!NOTE]
> 套餐额度用完后会使用已购余额，请在 [Studio](https://commandcode.ai/billing) 检查余额和自动充值设置。

## 安全

- 认证文件等同于账号访问权限。请限制认证文件和管理面板的访问，切勿提交、分享或写入日志。
- 不要分享登录链接。CPA 可从公网访问时，请使用 HTTPS。
- 管理密钥仅供浏览器发起本次请求，不会注入页面，也不会写入认证文件。
- 请遵守 Command Code 条款，勿转售或共享账号。
- 上游接口与条款可能变化，请确认你的使用方式符合平台规定。

## 开发

需要 Go 1.26.12、CGO 和 C 编译器。以 Linux 为例：

```sh
go test -race -mod=readonly ./...
mkdir -p dist
CGO_ENABLED=1 go build -mod=readonly -trimpath -buildmode=c-shared \
  -ldflags '-s -w -X main.version=0.1.0-dev' \
  -o dist/provider-command-code.so .
```

| 触发 | 发布内容 |
|---|---|
| 推送 `main` | Linux amd64 Nightly，只保留最新一个 |
| `vX.Y.Z` 标签 | 6 个平台的正式包，并创建 GitLab Release |

两者都会刷新[插件注册表](https://gitlab.soraharu.com/XiaoXi/cpa-plugins-registry)，旧包的保留规则也见该仓库。

## 许可证

[MIT](LICENSE)。再分发时请保留 [NOTICE](NOTICE)。服务商名称与图标仅用于标识。

额度字段参照官方 CLI 和 [MyuriKanao/cpa-plugin-commandcode-studio](https://github.com/MyuriKanao/cpa-plugin-commandcode-studio)（MIT）核对，未复制其代码。
