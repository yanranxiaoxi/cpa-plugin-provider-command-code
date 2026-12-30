[English](./README.md) | [简体中文](./README.zh-Hans.md)

# Command Code Provider

[GitHub Releases](https://github.com/yanranxiaoxi/cpa-plugin-provider-command-code/releases) · [GitLab Releases](https://gitlab.soraharu.com/XiaoXi/cpa-plugin-provider-command-code/-/releases)

A native [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) (CPA) v8 plugin that connects the
[Command Code Provider API](https://commandcode.ai/docs/provider) with an API key. It works with GOAT, Pro, Max and Team
plans, and with pay-as-you-go credits.

> [!IMPORTANT]
> The $1 **Go** plan is not supported. Command Code [allows it only in its own clients](https://commandcode.ai/docs/plans/go#command-code-only),
> and this plugin does not work around that.

This is an unofficial plugin, not affiliated with Command Code.

## Features

| Feature | Details |
|---|---|
| **Live model catalogue** | Claude, GPT, Gemini and open models from the official catalogue, with no built-in list |
| **Right endpoint per model** | Uses the endpoint each model supports, and converts the protocol when a client speaks another one |
| **Quota** | 5-hour and weekly windows, remaining monthly credits, and purchased and free balances |
| **Reasoning levels** | Forwards reasoning settings for supported models, including Claude effort levels |

## Quick start

You need CPA v8 with plugin support and its management panel, CPAMC.

### 1. Install

Back up the configuration and credentials. Merge the example into your existing `plugins` section, restart CPA, then install and enable `provider-command-code` in the CPAMC plugin store.

```yaml
plugins:
  enabled: true
  store-sources:
    - https://cpa.registry.soraharu.com/registry.json
```

<details>
<summary>Install manually</summary>

Download the ZIP for the CPA host OS and architecture from either release page above. Verify its SHA256 against `checksums.txt` on GitHub or `SHA256SUMS` on GitLab for that release. Extract only the library into the matching plugin directory, for example
`plugins/linux/amd64/provider-command-code.so` (`.dylib` on macOS,
`.dll` on Windows). Merge this into your config and restart CPA:

```yaml
plugins:
  enabled: true
  configs:
    provider-command-code:
      enabled: true
```

</details>

| Channel | Platforms | Registry |
|---|---|---|
| Stable | Linux, macOS 12+, Windows; amd64 and arm64 | `https://cpa.registry.soraharu.com/registry.json` |
| GitHub Releases | Linux, macOS 12+, Windows; amd64 and arm64 | `https://cpa.registry.soraharu.com/github/registry.json` |
| Nightly | Linux amd64 | `https://cpa.registry.soraharu.com/nightly/registry.json` |

Use one source for this plugin. To switch from the GitLab stable example, replace its URL with the GitHub or Nightly URL. The GitHub source resolves the latest stable release and is subject to GitHub API rate limits. Linux builds need glibc 2.17 or later, so Alpine and other musl systems are not supported.

### 2. Connect an account

1. In CPAMC, open **OAuth Login → Command Code**. This is a CPA-hosted API key form, not third-party OAuth. No callback URL is needed.
2. Select [Manage API Key ↗](https://commandcode.ai/settings/keys) to open Command Code Studio. Return to the form within 5 minutes and enter a key eligible for the Provider API.
3. Setup checks the key and plan without running a model. Individual refresh checks the account without rotating the key. Reconnect after revoking a key.

On your own HTTPS form, enter the **original CPA management key**, not the bcrypt hash from the config. It authenticates requests to CPA, not to the provider. Never enter it on the provider’s website.

Copying the link, or running CPAMC and CPA at different addresses, requires the `CPA_ORIGIN` environment
variable, for example `https://cpa.example.org`. A reverse proxy must forward `/v0/resource/plugins/` and
`/v8/management/`. Restart CPA after changing environment variables.

The account type is `command-code`.

### 3. Check the result

The account appears under **Auth Files**, where you can view its models and set aliases or exclusions.
Refresh **Quota Management** to see the balance.

## Models

- The catalogue is public and is not filtered by plan. If your plan does not include a model, Command Code refuses the request.
- Chat Completions, Responses and Anthropic Messages are passed straight through when the model supports them. Otherwise CPA's own translators convert the request and response. Claude models, for example, only answer on Messages.
- Reasoning levels and image input are filled in from the public [models.dev](https://models.dev) catalogue. That request carries no credentials. For models it does not describe, reasoning settings are passed on unchanged.
- The Provider API accepts text and images only. Decision and image generation models are not registered.
- The plugin sends a hashed session ID per conversation, which Command Code requires.

## Quota

- Models share the plan's credits, but each has its own monthly allowance. A window shown as available does not guarantee every model.
- A used-up 5-hour or weekly window cools down the credential until it resets. Limits of a single model do not.

> [!NOTE]
> Purchased credits are used once the plan's limits run out. Check your balance and auto reload in [Studio](https://commandcode.ai/billing).

## Security

- Credential files grant access to your account. Restrict who can read them and the management panel, and never commit, share or log them.
- Do not share sign-in links. Use HTTPS when CPA is reachable from a public network.
- The management key is used only for requests from your browser to CPA. It is not embedded in the page or saved in the credential file.
- Follow the Command Code terms. Do not resell access or share accounts.
- Upstream APIs and terms may change. Make sure your use is permitted.

## Development

Requires Go 1.26.12, CGO and a C compiler. On Linux:

```sh
go test -race -mod=readonly ./...
mkdir -p dist
CGO_ENABLED=1 go build -mod=readonly -trimpath -buildmode=c-shared \
  -ldflags '-s -w -X main.version=0.1.0-dev' \
  -o dist/provider-command-code.so .
```

| Trigger | Published |
|---|---|
| Push to `main` | Nightly for Linux amd64; only the latest is kept |
| `vX.Y.Z` tag | Six platform ZIPs on GitLab, mirrored to GitHub Releases after tag verification |

Both refresh the [plugin registry](https://gitlab.soraharu.com/XiaoXi/cpa-plugins-registry), which also documents how
long older packages are kept.

## Licence

[MIT](LICENSE). Redistributions must keep [NOTICE](NOTICE). The provider's name and icon are used for identification only.

The quota fields were checked against the official CLI and [MyuriKanao/cpa-plugin-commandcode-studio](https://github.com/MyuriKanao/cpa-plugin-commandcode-studio) (MIT); no code was copied.
