# STW 中文界面字体

优先使用本机宋体。没有本机字体时，从本站加载精简的常用界面汉字。未收录的文字（如玩家自定义名称）由系统字体补齐。

来源为 [Noto Serif SC](https://github.com/google/fonts/tree/main/ofl/notoserifsc) 的 NotoSerifSC[wght].ttf，原文件 SHA-256 为 `050080d9255a86808f2945bffac582b31ef32bc36411ce29563b4961670c66f9`。使用 FontTools 4.69.1 截取 assist.js、stw_*.js 界面中的常用中文及标点，固定字重 400，去掉排版特性和 hinting，重命名为 Stoneage Song UI。用 Brotli 压缩为 WOFF2。授权文本见 [OFL 1.1](stw-song-OFL.txt)，并已嵌入字体名称表第 13 项。
