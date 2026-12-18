# 第三方代码声明

本项目计划移植以下两个 MIT 项目的部分 Go 代码。**截至规划阶段，仓库里还没有任何上游代码。**

移植时的规则：

1. 每个移植来的文件在开头写明来源仓库、提交和原路径。
2. 在下方"已移植文件"表登记。
3. 保留对应的版权声明和许可证全文。

| 上游 | 基准提交 | 计划用途 |
|---|---|---|
| [KyongSik-Yoon/gemini-desktop-linux](https://github.com/KyongSik-Yoon/gemini-desktop-linux) | `4a1375b6b44108307463aed912dcf273b011d1d1` | 协议编解码、登录、设备注册、对话流、任务桥接 |
| [xxnuo/gemini-desktop-linux](https://github.com/xxnuo/gemini-desktop-linux) | `4591539f700b46d61d317c4bb8febde17e39e621` | 连接器里的文件夹授权、备份、文件读取加固 |

## 已移植文件

| 本仓库路径 | 上游仓库与路径 | 提交 | 改动说明 |
|---|---|---|---|
| （暂无） | | | |

## KyongSik-Yoon/gemini-desktop-linux

```text
MIT License

Copyright (c) 2026 KyongSik Yoon

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## xxnuo/gemini-desktop-linux（`gemini-desktop-bin/LICENSE`）

```text
MIT License

Copyright (c) 2026 Gemini Linux integration contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
