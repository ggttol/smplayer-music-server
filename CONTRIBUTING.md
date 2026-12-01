# 参与贡献 / Contributing

> **重要声明**：本项目不提供任何音乐资源，只提供技术支持。Issue 与 PR 均不受理任何寻找音乐资源、网盘分享链接或破解相关的请求。  
> **Important Notice**: This project does not provide any music content; it only provides technical support. Issues or PRs requesting music files, cloud drive share links, or cracks will be closed.

欢迎为 SMPlayer Music Server 提交缺陷报告、改进建议与代码 PR！

## 技术支持渠道 / Support Channel

所有技术问题、缺陷反馈与功能建议请统一通过 [GitHub Issues](https://github.com/ggttol/smplayer-music-server/issues) 提交。

## 本地开发环境 / Development Setup

- **Go**：1.27+
- **Node.js**：24.x（用于 `web/` 与 `admin/` 前端）
- **ffmpeg / ffprobe**：用于音频解析、转码与端到端测试

```bash
# 运行全部后端检查与竞态测试
gofmt -l .
go vet ./...
go test -race ./...

# 构建并检查 Web 播放器与管理后台
(cd web && npm ci && npm run typecheck && npm run test && npm run build)
(cd admin && npm ci && npm run typecheck && npm run build)

# 构建单二进制
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=v1.0.0" -o smplayer ./cmd/smplayer
```

## 提交规范 / Pull Request Guidelines

1. 改动尽量聚焦单一主题，保持接口简洁，不堆砌冗余配置项。
2. 所有新增配置项与行为变更需同步更新 `config.example.json`、`README.md`、`README.en.md`、`docs/deploy.zh-CN.md` 与 `docs/deploy.en.md`。
3. 严禁在代码、测试、文档或示例中提交真实音频文件、个人域名/IP、账号密码或令牌；文档示例请使用虚构名称（如 `样例歌手甲`、`示例专辑`），测试音频请使用 `ffmpeg` 合成纯音。
4. 确保 `gofmt`、`go vet`、`go test -race ./...` 及前端 `typecheck` / `test` / `build` 全部通过。

## 许可协议 / License

向本仓库提交的代码贡献将按项目主协议 **GNU Affero General Public License v3.0 only (`AGPL-3.0-only`)** 许可发布，详见 [LICENSE](LICENSE)。
