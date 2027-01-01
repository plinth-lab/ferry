# Ferry iOS (SwiftUI + gomobile `Ferrycore.xcframework`)

## 架构概览

- **主应用 Target (`Ferry`)**：SwiftUI 4 标签页（代理与订阅、消息与设备互联、Pinboards 收藏板、设置与云同步），通过 `Shared/FerryCoreBridge.swift` 调用内嵌 Go `Ferrycore.xcframework`。
- **网络扩展 Target (`FerryTunnel`)**：`NEPacketTunnelProvider`（`TunnelExtension/PacketTunnelProvider.swift`），与主应用共享 App Group (`group.com.plinthlab.ferry`)，自动应用 `32 MiB` Go 内存软上限以安全满足 Apple 50 MiB NetworkExtension 硬约束；真机接管 `utun` FD，模拟器或受限环境下自动降级回环 `NEProxySettings`。

## 构建步骤

### 1. 编译 `Ferrycore.xcframework`

```bash
# 仅 iOS Simulator (arm64)，速度快，用于本地编译与模拟器验证
IOS_TARGET=iossimulator/arm64 ./scripts/build_ios_xcframework.sh

# 真机 + 模拟器完整双切片 XCFramework
./scripts/build_ios_xcframework.sh
```

### 2. 模拟器无签名编译验证

```bash
xcodebuild \
  -project apps/ios/Ferry.xcodeproj \
  -target Ferry \
  -configuration Debug \
  -sdk iphonesimulator \
  ARCHS=arm64 ONLY_ACTIVE_ARCH=NO \
  CODE_SIGNING_ALLOWED=NO \
  build
```

### 3. 真机签名部署

在 Xcode 中打开 `apps/ios/Ferry.xcodeproj`，为 `Ferry` 与 `FerryTunnel` 两个 Target 分别勾选 **Automatically manage signing**，配置拥有 `Network Extensions (Packet Tunnel)` 与 `App Groups` 能力的 Apple Developer Team，并将 `group.com.plinthlab.ferry` 替换为你的 Team App Group ID 后即可部署至真机。
