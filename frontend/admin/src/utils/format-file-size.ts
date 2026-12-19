/**
 * 文件大小格式化：≤1024 字节显示 B，之后依次进位到 KB / MB / GB，
 * 最多保留 2 位小数并去掉多余的 .0 / .00。
 */
const UNITS = ["B", "KB", "MB", "GB"] as const;

function trimDecimals(value: number): string {
  return value.toFixed(2).replace(/\.?0+$/, "");
}

export function formatFileSize(bytes: unknown): string {
  if (bytes == null || bytes === "") return "—";
  const size = Number(bytes);
  if (!Number.isFinite(size) || size < 0) return "—";
  if (size <= 1024) return `${Math.round(size)} B`;
  let value = size;
  let unit = 0;
  while (value > 1024 && unit < UNITS.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${trimDecimals(value)} ${UNITS[unit]}`;
}
