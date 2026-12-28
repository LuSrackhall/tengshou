// 仅本机模式（http.allow_lan=false）下的共享切换指引文案。
// 与 internal/service/onboarding.go 的 signature_lan 自检保持同一口径。

export const LAN_MODE_STEPS =
  "把 config.json 的 http.allow_lan 改为 true（或启动时去掉 --loopback），" +
  "保存后重启腾手；手机与电脑连接同一 Wi-Fi 后即可扫码。";

export const LAN_MODE_BLOCKED_SHORT = "仅本机模式不可用";

export const LAN_MODE_BLOCKED_DETAIL =
  "当前为仅本机模式，无法生成手机可扫的自助建档二维码 / 海报或扫码签名。" +
  LAN_MODE_STEPS;
