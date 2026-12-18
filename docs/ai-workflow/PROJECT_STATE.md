# 项目状态

更新日期：2026-12-18

## 现在在哪

规划阶段完成，没有功能代码。下一个里程碑是 M0 协议验证。

## 已验证

- 上游 KyongSik-Yoon `4a1375b` 的 `proto`、`auth`、`punctual`、`scotty`、`config` 可在 Windows 编译。前 4 个的测试通过，`config` 有 1 个测试失败（`TestCollectBootstrapFilesIncludesScreenshotHygieneRule`），原因未查。
- `os.Root` 在 Windows 上的拦截范围和缺口，见架构第 6.1 节。

## 未验证

PRD 第 10 节的 H1 到 H6 全部未验证。还没有用任何账号登录或调用过服务器。

## 等维护者决定

- OQ-1：OAuth 客户端凭据方案，M0 结束时定
- OQ-2：M0 使用哪个非主力账号，开工前定

## 下一步

从 M0-1 开始：建 Go 模块，移植 `proto` 和 `auth`。
