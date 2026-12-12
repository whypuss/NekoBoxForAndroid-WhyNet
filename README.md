# NekoBox (macOS + Android Unified)

[![Build & Release NekoBox (macOS + Android)](https://github.com/whypuss/nekobox/actions/workflows/build-whynet.yml/badge.svg)](https://github.com/whypuss/nekobox/actions/workflows/build-whynet.yml)
[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-orange.svg)](LICENSE)

統一倉庫管理的跨平台代理客戶端，同時提供 **macOS 桌面端（Apple Silicon + Intel Universal）** 與 **Android 手機端 APK**，全面整合自研 **WhyNet (WhyTLS + WhyUDP)**、**Cloudflare WARP MASQUE**、**Snell (v4–v6)**、**NaiveProxy (H2/H3 原生免插件)** 與 **AnyReality**。

## 下載安裝

前往 [GitHub Releases](https://github.com/whypuss/nekobox/releases) 一次取得雙端最新安裝包：

| 平台 | 安裝包 | 說明 |
|---|---|---|
| **macOS 通用版 (M1–M4 + Intel)** | `Nekobox-Mac-*-universal.dmg` | 推薦，macOS 12+ 原生 AppKit + WebKit 三內核客戶端 |
| **macOS Apple Silicon / Intel** | `Nekobox-Mac-*-arm64.dmg` / `*-x64.dmg` | 單架構獨立版本 |
| **Android (多數現代手機)** | `NekoBox-*-arm64-v8a.apk` | 包名 `moe.nb4a.whynet`，支援直接覆蓋升級保留所有節點 |
| **Android 其他架構** | `NekoBox-*-armeabi-v7a.apk` / `x86.apk` / `x86_64.apk` | 32-bit ARM / 模擬器版本 |

### macOS 一鍵免隔離安裝（無 Gatekeeper 風險彈窗）

```bash
curl -fsSL https://raw.githubusercontent.com/whypuss/nekobox/main/mac/scripts/install.sh | bash
```

若已手動把 DMG 拖進「應用程式」：

```bash
xattr -cr /Applications/Nekobox-Mac.app && open -a /Applications/Nekobox-Mac.app
```

## 雙端支援的核心與協議

### macOS 端 (`mac/`)
- **三內核融合**：sing-box `v1.14.4` + Xray-core + Mihomo (Clash.Meta)
- **新增 / 升級協議**：
  - **WhyNet (WhyTLS + WhyUDP)**：零 SNI Ghost-TCP + Silent-Drop QUIC (BBRv2/Brutal) 雙通道自研協議，完整支援 `whynet://` 與 Clash YAML
  - **Snell (v1–v6)**：v4/v5/v6 直走原生 sing-box Snell 引擎，支援 `snell://` 標準與 Surge/Shadowrocket Base64 格式
  - **NaiveProxy (H2 / H3)**：純 Go 原生內建 HTTP/2 (uTLS Chrome) + HTTP/3 (QUIC BBRv2) + Variant-1 Padding + UoT
  - **MASQUE / AnyTLS / VLESS-REALITY / Hysteria 2 / TUIC v5 / WireGuard / AmneziaWG / Mieru**
- **UI**：Liquid Glass 3.0 液態玻璃 & 懷舊雙界面（21 套主題色）

### Android 端 (`app/` + `libcore/`)
- **基於 MatsuriDayo/NekoBoxForAndroid 深度擴展**：
  - **WhyNet (WhyTLS + WhyUDP)**：原生 Go 引擎，P1 單主道隱蔽 + 熔斷切換 + 7MB UDP 緩衝優化
  - **Cloudflare WARP MASQUE (`type: masque`)**：原生 HTTP/3 `cf-connect-ip` + gVisor L3 雙棧，相容 `MASQUE-To-Clash-H3` YAML 一鍵匯入
  - **Snell (v4 / v5 / v6)**：原生內建 `sing-snell` 引擎，支援 `snell://`、Shadowrocket Base64、Clash YAML 與手動編輯
  - **NaiveProxy (原生免插件)**：直接內建於 `libcore`，免安裝外部插件 APK，支援 `naive+https://`、`naive+quic://`、`http2://`、`http3://`
  - **AnyReality**：AnyTLS 支援 REALITY `pbk` / `sid`
  - **VLESS-REALITY / VMess / Trojan / Hysteria 1/2 / TUIC / Shadowsocks / WireGuard / ShadowTLS / SSH**

## 倉庫結構

```text
.
├── app/                   # Android App (Kotlin / Java / Material UI)
├── libcore/               # Android Go 核心 (sing-box + WhyNet / MASQUE / Snell / Naive)
├── mac/                   # macOS 客戶端 (Go 三內核 + Objective-C AppKit/WebKit + Web UI)
└── .github/workflows/     # 雙平台統一編譯與 GitHub Release 自動發佈流水線
```
