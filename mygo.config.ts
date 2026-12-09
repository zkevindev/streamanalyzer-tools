// Keep the installed executable and bundle identity so upgrades, system
// permissions and existing desktop data continue to refer to the same app.
const version = process.env.STREAMANALYZER_BUILD_VERSION || "0.0.0-dev";
const publicKey = process.env.STREAMANALYZER_UPDATE_PUBLIC_KEY?.trim();

export default {
  name: "streamanalyzer",
  slug: "streamanalyzer",
  identifier: "com.wails.streamanalyzer",
  version,
  license: "MIT",
  icon: "build/appicon.png",
  main: "./cmd/desktop",
  out: "build/bin",
  buildCommand: "npm --prefix frontend run build",
  macos: {
    dmgTitle: "Stream Analyzer",
    minimumSystemVersion: "12.0",
    infoPlist: {
      CFBundleName: "Stream Analyzer",
      CFBundleDisplayName: "Stream Analyzer",
      NSAppTransportSecurity: { NSAllowsLocalNetworking: true },
      NSLocalNetworkUsageDescription: "用于发现局域网摄像头和 NVR，并执行 RTSP 与 ONVIF 流媒体排障。",
    },
  },
  windows: { displayName: "Stream Analyzer" },
  linux: { formats: ["deb"], categories: ["AudioVideo", "Utility"] },
  ...(publicKey && !version.includes("-") && {
    updates: { publicKey, github: "zkevindev/streamanalyzer-tools", deltas: 0 },
  }),
};
