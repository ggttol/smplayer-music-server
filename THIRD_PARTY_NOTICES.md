# Third-Party Notices / 第三方组件与数据授权声明

SMPlayer Music Server is licensed under the **GNU Affero General Public License v3.0 only (`AGPL-3.0-only`)** (see [LICENSE](LICENSE)).

This project incorporates or bundles the following third-party open-source software and linguistic data files. All Go and npm software dependencies listed below are under permissive licenses compatible with AGPL-3.0.

---

## 1. Go Dependencies (`go.mod`)

### Direct Dependencies

| Module | Version | License |
| --- | --- | --- |
| `github.com/mozillazg/go-pinyin` | `v0.21.0` | MIT |
| `golang.org/x/crypto` | `v0.58.0` | BSD-3-Clause |
| `golang.org/x/image` | `v0.47.0` | BSD-3-Clause |
| `golang.org/x/sys` | `v0.49.0` | BSD-3-Clause |
| `golang.org/x/term` | `v0.47.0` | BSD-3-Clause |
| `golang.org/x/text` | `v0.43.0` | BSD-3-Clause |
| `modernc.org/sqlite` | `v1.61.0` | BSD-3-Clause |

### Indirect Dependencies

| Module | Version | License |
| --- | --- | --- |
| `github.com/dustin/go-humanize` | `v1.1.0` | MIT |
| `github.com/google/uuid` | `v1.6.0` | BSD-3-Clause |
| `github.com/mattn/go-isatty` | `v0.0.24` | MIT |
| `github.com/ncruces/go-strftime` | `v1.1.0` | MIT |
| `github.com/remyoudompheng/bigfft` | `v0.0.0-20230129092748-24d4a6f8daec` | BSD-3-Clause |
| `modernc.org/libc` | `v1.79.0` | BSD-3-Clause |
| `modernc.org/mathutil` | `v1.7.1` | BSD-3-Clause |
| `modernc.org/memory` | `v1.12.1` | BSD-3-Clause |

---

## 2. Frontend Dependencies (`web/` and `admin/`)

### Runtime Dependencies (Bundled into Embedded SPA)

| Package | Version | License | Used In |
| --- | --- | --- | --- |
| `vue` (and `@vue/*` runtime/compiler packages) | `3.5.43` | MIT | `web`, `admin` |
| `vue-router` | `4.6.4` | MIT | `web`, `admin` |
| `lucide-vue-next` | `0.475.0` | ISC | `web` |
| `@vue/devtools-api` | `6.6.4` | MIT | `web`, `admin` |
| `@babel/parser`, `@babel/types`, `@babel/helper-*` | `7.29.x` | MIT | `web`, `admin` |
| `@jridgewell/sourcemap-codec` | `1.6.0` | MIT | `web`, `admin` |
| `csstype` | `3.2.3` | MIT | `web`, `admin` |
| `entities` | `7.0.1` | BSD-2-Clause | `web`, `admin` |
| `estree-walker` | `2.0.2` | MIT | `web`, `admin` |
| `magic-string` | `0.30.21` | MIT | `web`, `admin` |
| `nanoid` | `3.3.20` | MIT | `web`, `admin` |
| `picocolors` | `1.1.1` | ISC | `web`, `admin` |
| `postcss` | `8.5.32` | MIT | `web`, `admin` |
| `source-map-js` | `1.2.2` | BSD-3-Clause | `web`, `admin` |
| `typescript` | `5.9.3` | Apache-2.0 | `web`, `admin` |

### Build & Test Tooling (`devDependencies`)

Build/test dependencies (`vite`, `@vitejs/plugin-vue`, `vue-tsc`, `vitest`, `jsdom`, `@types/node`, and transitive build packages) are used only at build/test time and are licensed under MIT, MIT-0, ISC, BSD-2-Clause, BSD-3-Clause, Apache-2.0, BlueOak-1.0.0, and CC0-1.0.

---

## 3. Embedded Linguistic Data Files

### OpenCC Dictionaries (`internal/t2s/TSCharacters.txt`, `internal/t2s/TSPhrases.txt`)

- **Source**: [OpenCC (Open Chinese Convert)](https://github.com/BYVoid/OpenCC) v1.1.9
- **Copyright**: Copyright (c) Carbo Kuo and OpenCC contributors
- **License**: Apache License 2.0 (`Apache-2.0`)
- Used for Traditional-to-Simplified Chinese normalization in search and metadata matching.

### Cantonese Jyutping Dictionary (`internal/lyrics/jyutping.txt.gz`)

See also [internal/lyrics/JYUTPING-NOTICE.md](internal/lyrics/JYUTPING-NOTICE.md).

- **Source 1**: [rime-cantonese](https://github.com/rime/rime-cantonese) (`jyut6ping3.chars.dict.yaml` and `jyut6ping3.words.dict.yaml`)
  - **Copyright**: © rime-cantonese contributors
  - **License**: Creative Commons Attribution 4.0 International ([CC BY 4.0](https://creativecommons.org/licenses/by/4.0/))
  - **Modifications**: Filtered to retain highest-weight character readings and multi-character exceptions, plus Simplified Chinese equivalents.
  - Note: This dictionary asset remains governed by its upstream CC BY 4.0 license and attribution notice; it is not relicensed under AGPL-3.0.
- **Source 2**: [OpenCC](https://github.com/BYVoid/OpenCC) (`TSCharacters.txt` and `STCharacters.txt`)
  - **Copyright**: © Carbo Kuo and OpenCC contributors
  - **License**: Apache License 2.0 (`Apache-2.0`)

---

## 4. Container Runtime Packages (`Dockerfile`)

The Docker image is built on `debian:trixie-slim` and installs unmodified Debian packages at image build time:

- **`ffmpeg` / `ffprobe`**: Invoked strictly as separate command-line subprocesses (not linked into the Go binary). Debian's `ffmpeg` package is distributed under GNU GPLv2+ / GPLv3+ / LGPLv2.1+ (depending on enabled codecs). Anyone redistributing compiled container images containing Debian `ffmpeg` packages should ensure GPL/LGPL corresponding source availability (provided upstream via Debian source packages for the matching release).
- **`fonts-noto-cjk`**: Licensed under the SIL Open Font License 1.1 (`OFL-1.1`), used for rendering CJK text on generated fallback album covers.
- **`ca-certificates` / `tzdata`**: Standard Debian system data packages.
