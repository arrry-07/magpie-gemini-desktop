# magpie-gemini-desktop

[中文](README.md)

Lets the agents you run in Orca hand file work to Gemini desktop's task mode through [Magpie](https://usemagpie.ai/). Files are read and written on your own Windows PC, only inside folders you have authorized.

> **Status: planning. There is no usable program yet.** The next step is protocol validation (M0), which decides whether the project goes ahead.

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
- [Contributing](CONTRIBUTING.md) and [Security](SECURITY.md)

## Before you use it

- This is an unofficial community project, not affiliated with Google. Gemini is a trademark of Google.
- It relies on undocumented protocols. **Using it may violate Google's terms of service and your account may be restricted.** Do not use your main account.
- The repository does not contain or accept official program files, OAuth credentials or tokens.
- It has no features for evading quotas or abuse detection.

## Credits

The protocol and connector work builds on two MIT projects, [KyongSik-Yoon/gemini-desktop-linux](https://github.com/KyongSik-Yoon/gemini-desktop-linux) and [xxnuo/gemini-desktop-linux](https://github.com/xxnuo/gemini-desktop-linux). See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## License

[MIT](LICENSE)
