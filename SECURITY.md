# 安全策略 / Security Policy

## 支持版本 / Supported Versions

| 版本 / Version | 安全更新支持 / Supported |
| --- | --- |
| `v1.0.x` | 是 / Yes |

## 漏洞上报 / Reporting a Vulnerability

**请勿通过公开的 GitHub Issue 披露安全漏洞。**  
**Please do not report security vulnerabilities through public GitHub issues.**

请通过本仓库的 **GitHub 私密漏洞报告（GitHub Private Vulnerability Reporting）** 提交安全问题：
- 打开仓库页面 → **Security** → **Advisories** → **Report a vulnerability**
- 地址：`https://github.com/ggttol/smplayer-music-server/security/advisories/new`

请在报告中尽量包含：
1. 受影响的版本号与部署方式（Docker / 二进制 / 反向代理配置）；
2. 清晰的复现步骤或最小概念验证（PoC）；
3. 预期安全影响范围。

## 安全设计与部署注意事项 / Security Notes

- **密码存储**：用户密码仅以单向 `bcrypt` 哈希保存在 `users.pass_hash` 中，不存在明文或可逆密码存储；会话令牌仅存储 SHA-256 哈希。
- **Subsonic 认证与 HTTPS**：Subsonic 接口（`/rest/*`）仅支持密码认证（`p=` 或 `enc:`），不支持 `token + salt`（MD5）或 `apiKey`。在非本机环境部署时**必须启用 HTTPS**。
- **反代真实 IP 与限速**：默认忽略 `X-Forwarded-For`（且始终忽略 `X-Real-IP`）以防止伪造 IP 绕过登录限速；放在 Caddy / nginx 后时请在 `config.json` 中精确配置 `trusted_proxies` 并开启 `secure_cookies: true`。
- **只读曲库与路径隔离**：本地音乐目录仅以只读方式访问，拒绝路径穿越与指向 `music_dirs` 之外的符号链接。
