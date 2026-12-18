# magpie-gemini-desktop

[中文](README.md)

Lets the agents you run in Orca hand file work to Gemini desktop's task mode through [Magpie](https://usemagpie.ai/). Files are read and written on your own Windows PC, only inside folders you have authorized. The offline file-safety and task engine can be built and tested without a Google account.

> **Status: offline MVP and pre-release engineering complete.** The local file executor, gate, backup and task engine are testable without an account. Real Google sign-in and M0-A5 device validation remain maintainer-only checks.

## Quick start

```powershell
go build -o bin\mgd.exe .\cmd\mgd
.\bin\mgd.exe auth sources
.\bin\mgd.exe folder add --mode ro D:\work\notes
.\bin\mgd.exe doctor --bundle .\mgd-doctor.zip
.\bin\mgd.exe magpie install --print
.\bin\mgd.exe magpie uninstall --print
.\bin\mgd.exe autostart install --print
.\bin\mgd.exe eval
```

`magpie install --print` and `autostart ... --print` only show a plan. They do not create local credentials or change Magpie, Startup, or the registry. `doctor --bundle` writes a new ZIP only after its fail-closed redaction scan. Run `go test -count=1 ./...` to execute the same offline suite used by CI.

## How it is meant to work

1. An agent submits a file task over MCP.
2. Gemini reasons in the cloud and asks this machine to read or write files.
3. `mgd` (this project) checks the authorization, backs up the original file, then acts.
4. The agent gets the answer and a list of changes taken from the local execution log, not from what the model says it did.

This is not a chat-to-API proxy. To use Gemini as a model, see [magpie-gemini-web](https://github.com/BUKOWSKIREAL/magpie-gemini-web).

## Documents

The design documents are in Chinese. Issues and pull requests in English are welcome.

- [PRD](docs/20261218-v0.1-prd.md): scope, non-goals, success criteria, risks
- [Architecture](docs/20261218-v0.1-architecture.md): modules, flows, security boundary, interfaces
- [Roadmap](docs/20261218-v0.1-roadmap.md): milestones and tasks
- [AI Studio fallback design](docs/20261219-ai-studio-fallback-design.md): backend seam and migration plan
- [Project state](docs/ai-workflow/PROJECT_STATE.md): verified and unverified work
- [Contributing](CONTRIBUTING.md) and [Security](SECURITY.md)

## Before you use it

- This is an unofficial community project, not affiliated with Google. Gemini is a trademark of Google.
- It relies on undocumented protocols. **Using it may violate Google's terms of service and your account may be restricted.** Do not use your main account.
- The repository does not contain or accept official program files, OAuth credentials or tokens.
- It has no features for evading quotas or abuse detection.
- `doctor --bundle` exports only redacted runtime summaries, authentication metadata summaries and task states. It excludes prompts, file contents and complete private paths.
- `autostart` targets the current user level and does not require administrator access. Use `--print` for a preview.

## Credits

The protocol and connector work builds on two MIT projects, [KyongSik-Yoon/gemini-desktop-linux](https://github.com/KyongSik-Yoon/gemini-desktop-linux) and [xxnuo/gemini-desktop-linux](https://github.com/xxnuo/gemini-desktop-linux). See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## License

[MIT](LICENSE)
