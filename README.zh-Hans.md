[English](./README.md) | [简体中文](./README.zh-Hans.md)

# Command Code Provider

[GitHub Releases](https://github.com/yanranxiaoxi/cpa-plugin-provider-command-code/releases) · [GitLab Releases](https://gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-command-code/-/releases)

[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)（CPA）v8 原生插件，通过 API Key 接入
[Command Code Provider API](https://commandcode.ai/docs/provider)，支持 GOAT、Pro、Max、Team 套餐和按量付费。

> [!IMPORTANT]
> 不支持 $1 的 **Go** 套餐。Command Code [只允许在其官方客户端中使用该套餐](https://commandcode.ai/docs/plans/go#command-code-only)，
> 本插件不会绕过这一限制。

本项目为非官方插件，与 Command Code 无隶属关系。

## 特性

| 功能 | 说明 |
|---|---|
| **动态模型目录** | 从官方目录读取 Claude、GPT、Gemini 和开放模型，没有内置名单 |
| **按模型选择端点** | 使用各模型支持的端点，客户端协议不同时自动转换 |
| **额度** | 显示 5 小时和每周窗口、本月剩余额度，以及已购与赠送余额 |
| **推理档位** | 传递受支持模型的推理强度，包括 Claude 的 effort 档位 |

## 快速开始

需要支持插件的 CPA v8 及其管理面板 CPAMC。

### 1. 安装

安装前备份配置和认证目录。将下方示例合并到已有的 `plugins` 配置中，重启 CPA，再从 CPAMC 插件商店安装并启用 `provider-command-code`。

```yaml
plugins:
  enabled: true
  store-sources:
    - https://cpa.registry.soraharu.com/registry.json
```

<details>
<summary>手动安装</summary>

从页首发布链接下载与 CPA 主机系统和架构匹配的 ZIP。按下载来源核对同版本的 SHA256：GitHub 提供 `checksums.txt`，GitLab 提供 `SHA256SUMS`。仅将解压后的动态库放入对应插件目录，例如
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
| GitHub Releases | Linux、macOS 12+、Windows，amd64 与 arm64 | `https://cpa.registry.soraharu.com/github/registry.json` |
| Nightly | Linux amd64 | `https://cpa.registry.soraharu.com/nightly/registry.json` |

同一插件只选一个源。上例使用 GitLab 正式版；也可替换为 GitHub 源（通过 GitHub API 查询最新正式版，可能受速率限制）或 Nightly。Linux 包需要 glibc 2.17 及以上，不支持 Alpine 等 musl 系统。

### 2. 接入账号

1. 在 CPAMC 打开 **OAuth 登录 → Command Code**。这是 CPA 托管的 API Key 表单，不是第三方 OAuth，不需要回调链接。
2. 点击[管理 API Key ↗](https://commandcode.ai/settings/keys) 打开 Command Code Studio，在 5 分钟内返回表单并填写支持 Provider API 的密钥。
3. 接入时插件检查密钥和套餐，不调用模型。单独续期只验证账号，不会换发密钥。密钥撤销后请重新接入。

在你控制的 HTTPS 接入页输入 **CPA 管理密钥原文**，不要填写配置中的 bcrypt 哈希。管理密钥用于验证 CPA 管理权限，不是服务商的 API Key；不要在服务商网站填写它。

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
- 管理密钥仅用于浏览器向 CPA 发起的管理请求，不会注入页面，也不会写入认证文件。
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
| `vX.Y.Z` 标签 | 在 GitLab 发布 6 个平台的正式包，核对标签后同步到 GitHub Releases |

两者都会刷新[插件注册表](https://gitlab.soraharu.com/XiaoXi/cpa-plugins-registry)，旧包的保留规则也见该仓库。

## 许可证

[MIT](LICENSE)。再分发时请保留 [NOTICE](NOTICE)。服务商名称与图标仅用于标识。

额度字段参照官方 CLI 和 [MyuriKanao/cpa-plugin-commandcode-studio](https://github.com/MyuriKanao/cpa-plugin-commandcode-studio)（MIT）核对，未复制其代码。
