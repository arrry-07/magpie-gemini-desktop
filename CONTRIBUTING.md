# 参与贡献

欢迎任何人提 issue 和 PR，中文或英文都可以。English issues and pull requests are welcome.

## 现在最需要什么

项目在规划阶段，以下帮助最有用：

- 指出 [PRD](docs/20261218-v0.1-prd.md) 和 [架构](docs/20261218-v0.1-architecture.md) 里的错误、遗漏或更简单的做法
- 补充 Windows 上的文件越权写法，加入测试集
- 对照 [路线图](docs/20261218-v0.1-roadmap.md) 认领任务，开工前先开 issue 说一声

## 提交 PR

1. Fork 仓库，从 `main` 建分支。
2. 一个 PR 只做一件事。较大的改动先开 issue 讨论。
3. 有行为变化就要有测试，失败场景也要覆盖。
4. 移植别人的代码时，保留原版权声明，并登记到 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。只接受与 MIT 兼容的许可证。

提交 PR 即表示你同意按 [MIT](LICENSE) 许可发布你的改动。

## 绝对不要提交

- OAuth 客户端凭据、令牌、Cookie、抓包文件
- 邮箱、设备编号、真实用户名或带用户名的路径
- 官方客户端的程序文件、资源或反编译出来的代码
- 规避限额、绕过风控、批量使用账号的功能

如果不小心提交了凭据，请立刻在 Google 账号里撤销授权。删除提交并不能收回已经公开的内容。
