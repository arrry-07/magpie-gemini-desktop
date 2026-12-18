# 安全

## 报告漏洞

请**不要**用公开 issue 报告安全问题。到仓库的 [Security 页面](https://github.com/arrry-07/magpie-gemini-desktop/security/advisories/new) 私下提交，写明影响、复现步骤和版本。

Please report vulnerabilities privately through the link above, not in a public issue.

## 我们特别关心

- 读写到了授权文件夹之外
- 没有备份就覆盖了文件，或在取消任务后仍有写入
- 其他对话、网页或局域网设备能驱动本机执行操作
- 日志、诊断包或任务记录里出现令牌、邮箱、文件内容

## 支持范围

项目还没有发布版本。发布后只维护最新版本。

以同一 Windows 用户身份运行的恶意程序不在防护范围内，它本来就能访问这些文件。
