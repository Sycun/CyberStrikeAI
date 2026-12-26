import { isRetryableAssistantError, type AssistantMessage } from "@earendil-works/pi-ai";

const NON_RETRYABLE_COMPAT_QUOTA_OR_AUTH_PATTERN = new RegExp([
  "余额不足",
  "余额已用尽",
  "额度不足",
  "额度已用尽",
  "预扣费额度",
  "配额不足",
  "配额已用尽",
  "欠费",
  "套餐已到期",
  "令牌已过期",
  "令牌状态不可用",
  "无效的令牌",
  "未授权",
  "account[ _-]?deactivated",
  "accountoverdue",
  "arrearage",
  "insufficient[ _-]?balance",
  "insufficient[ _-]?credits",
  "credit balance is too low",
  "invalid[ _-]?api[ _-]?key",
  "authentication[ _-]?error",
  "authentication failed",
  "permission[ _-]?error",
  "(?<![a-z0-9])(?:401|402|403)(?![a-z0-9])",
].join("|"), "i");

const RETRYABLE_COMPAT_TRANSIENT_PATTERN = new RegExp([
  "上游负载已饱和",
  "当前分组上游",
  "负载已饱和",
  "系统繁忙",
  "服务(?:器)?繁忙",
  "请求过于频繁",
  "并发(?:数)?超限",
  "触发限(?:流|速)",
  "请求频率超限",
  "渠道(?:暂时)?不可用",
  "暂无可用渠道",
  "无可用渠道",
  "请稍后再试",
  "稍后重试",
  "网络波动",
  "网关超时",
  "上游(?:响应)?超时",
  "流式传输中断",
  "响应流提前关闭",
  "连接被重置",
  "网络连接中断",
  "no[ _-]?available[ _-]?channel",
  "channel[ _-]?unavailable",
  "bad_response_status_code",
  "UND_ERR_HEADERS_TIMEOUT",
  "UND_ERR_BODY_TIMEOUT",
  "UND_ERR_CONNECT_TIMEOUT",
  "UND_ERR_SOCKET",
].join("|"), "i");

/**
 * Extends Pi's built-in retry classifier with Chinese and OpenAI-compatible
 * gateway transient overload/timeout markers while keeping quota/auth failures
 * non-retryable on the same physical channel.
 */
export function isCyberStrikeRetryableError(message: AssistantMessage | undefined): boolean {
  if (!message || message.stopReason !== "error" || !message.errorMessage) return false;
  const text = message.errorMessage;
  if (NON_RETRYABLE_COMPAT_QUOTA_OR_AUTH_PATTERN.test(text)) return false;
  if (isRetryableAssistantError(message)) return true;
  return RETRYABLE_COMPAT_TRANSIENT_PATTERN.test(text);
}
