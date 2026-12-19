import type { TFunction } from "i18next";
import type { ResourceRecord } from "@/api/system";

/** 文件类型的展示分组，对应列表「类型」列的人类可读标签。 */
export type FileTypeCategory =
  | "image"
  | "audio"
  | "video"
  | "pdf"
  | "word"
  | "excel"
  | "csv"
  | "ppt"
  | "archive"
  | "text"
  | "code"
  | "file"
  | "unknown";

export interface FileTypeInfo {
  category: FileTypeCategory;
  /** 展示用格式缩写（大写，如 PNG / MP4 / ZIP），无可用格式时为空串。 */
  format: string;
}

const CATEGORY_BY_EXTENSION: Record<string, FileTypeCategory> = {};
const registerExtensions = (extensions: string[], category: FileTypeCategory) => {
  for (const ext of extensions) CATEGORY_BY_EXTENSION[ext] = category;
};

registerExtensions(
  ["png", "jpg", "jpeg", "gif", "webp", "bmp", "svg", "avif", "ico", "tif", "tiff", "heic", "heif"],
  "image",
);
registerExtensions(["mp3", "wav", "ogg", "m4a", "aac", "flac", "wma", "amr", "opus"], "audio");
registerExtensions(["mp4", "webm", "mov", "m4v", "ogv", "avi", "mkv", "wmv", "flv"], "video");
registerExtensions(["pdf"], "pdf");
registerExtensions(["doc", "docx", "docm", "dot", "dotx", "odt"], "word");
registerExtensions(["xls", "xlsx", "xlsm", "xlsb"], "excel");
registerExtensions(["csv", "tsv"], "csv");
registerExtensions(["ppt", "pptx", "pps", "ppsx", "pot", "potx", "odp"], "ppt");
registerExtensions(["zip", "rar", "7z", "tar", "gz", "tgz", "bz2", "xz"], "archive");
registerExtensions(["txt", "md", "markdown", "log", "rtf", "json", "xml", "yaml", "yml", "toml", "ini", "conf"], "text");
registerExtensions(
  [
    "js", "jsx", "ts", "tsx", "css", "scss", "less", "html", "htm", "vue", "py", "go",
    "java", "kt", "c", "h", "cpp", "hpp", "cs", "php", "rb", "rs", "swift", "sh", "bat", "ps1", "sql",
  ],
  "code",
);

const FORMAT_BY_SUBTYPE: Record<string, string> = {
  jpeg: "JPG",
  "svg+xml": "SVG",
  "x-icon": "ICO",
  "x-png": "PNG",
  mpeg: "MP3",
  "x-wav": "WAV",
  "x-ms-wma": "WMA",
  mp4: "M4A",
  quicktime: "MOV",
  "x-msvideo": "AVI",
  "x-matroska": "MKV",
  plain: "TXT",
  "x-yaml": "YAML",
  "x-sh": "SH",
  "x-zip-compressed": "ZIP",
  "x-rar-compressed": "RAR",
  "x-7z-compressed": "7Z",
  "x-tar": "TAR",
  gzip: "GZ",
  "x-gzip": "GZ",
  "x-bzip2": "BZ2",
  "x-xz": "XZ",
  "vnd.ms-excel": "XLS",
  "vnd.openxmlformats-officedocument.spreadsheetml.sheet": "XLSX",
  "vnd.ms-powerpoint": "PPT",
  "vnd.openxmlformats-officedocument.presentationml.presentation": "PPTX",
  msword: "DOC",
  "vnd.openxmlformats-officedocument.wordprocessingml.document": "DOCX",
};

const APPLICATION_CATEGORIES: Array<{ test: (subtype: string) => boolean; category: FileTypeCategory }> = [
  { test: (s) => s === "pdf", category: "pdf" },
  {
    test: (s) =>
      s === "msword" ||
      s.includes("wordprocessingml") ||
      s === "vnd.oasis.opendocument.text",
    category: "word",
  },
  {
    test: (s) =>
      s === "vnd.ms-excel" ||
      s.includes("spreadsheetml") ||
      s === "vnd.oasis.opendocument.spreadsheet",
    category: "excel",
  },
  {
    test: (s) =>
      s === "vnd.ms-powerpoint" ||
      s.includes("presentationml") ||
      s === "vnd.oasis.opendocument.presentation",
    category: "ppt",
  },
  {
    test: (s) =>
      s === "zip" ||
      s === "x-zip-compressed" ||
      s === "x-rar-compressed" ||
      s === "x-7z-compressed" ||
      s === "x-tar" ||
      s === "gzip" ||
      s === "x-gzip" ||
      s === "x-bzip2" ||
      s === "x-xz",
    category: "archive",
  },
  { test: (s) => s === "json" || s === "xml" || s === "x-yaml" || s === "yaml", category: "text" },
  {
    test: (s) =>
      s === "javascript" ||
      s === "x-javascript" ||
      s === "x-sh" ||
      s === "x-httpd-php" ||
      s === "sql",
    category: "code",
  },
];

function normalizeExtension(row: ResourceRecord): string {
  const explicit = String(row.extension ?? "")
    .trim()
    .replace(/^\.+/, "")
    .toLowerCase();
  if (explicit) return explicit;
  const name = String(row.originalName ?? row.name ?? "").trim();
  const dot = name.lastIndexOf(".");
  if (dot > 0 && dot < name.length - 1) return name.slice(dot + 1).toLowerCase();
  return "";
}

function parseMime(raw: unknown): { type: string; subtype: string } | null {
  const mime = String(raw ?? "").split(";")[0].trim().toLowerCase();
  const slash = mime.indexOf("/");
  if (slash <= 0 || slash === mime.length - 1) return null;
  const type = mime.slice(0, slash).trim();
  const subtype = mime.slice(slash + 1).trim();
  return type && subtype ? { type, subtype } : null;
}

function subtypeFormat(subtype: string): string {
  const mapped = FORMAT_BY_SUBTYPE[subtype];
  if (mapped) return mapped;
  const cleaned = subtype.replace(/^x-/, "").split("+")[0];
  return /^[a-z0-9]+$/.test(cleaned) ? cleaned.toUpperCase() : "";
}

function infoFromMime(type: string, subtype: string): FileTypeInfo | null {
  if (type === "image") return { category: "image", format: subtypeFormat(subtype) || "IMG" };
  if (type === "audio") return { category: "audio", format: subtypeFormat(subtype) || "AUDIO" };
  if (type === "video") return { category: "video", format: subtypeFormat(subtype) || "VIDEO" };
  if (type === "text") {
    if (subtype === "csv" || subtype === "tab-separated-values") return { category: "csv", format: "" };
    if (subtype === "html" || subtype === "css" || subtype === "javascript") {
      return { category: "code", format: subtypeFormat(subtype) };
    }
    return { category: "text", format: subtypeFormat(subtype) || "TXT" };
  }
  if (type !== "application") return null;
  if (subtype === "octet-stream") return null;
  for (const entry of APPLICATION_CATEGORIES) {
    if (entry.test(subtype)) {
      const needsFormat =
        entry.category === "archive" || entry.category === "text" || entry.category === "code";
      return { category: entry.category, format: needsFormat ? subtypeFormat(subtype) : "" };
    }
  }
  return null;
}

/** 把资源记录归到可读的文件类型分组，并给出格式缩写。 */
export function describeFileType(row: ResourceRecord): FileTypeInfo {
  const ext = normalizeExtension(row);
  const mime = parseMime(row.mimeType);
  const extCategory = ext ? CATEGORY_BY_EXTENSION[ext] : undefined;
  if (extCategory) {
    const needsFormat =
      extCategory === "image" ||
      extCategory === "audio" ||
      extCategory === "video" ||
      extCategory === "archive" ||
      extCategory === "text" ||
      extCategory === "code";
    return { category: extCategory, format: needsFormat ? ext.toUpperCase() : "" };
  }
  if (mime) {
    const fromMime = infoFromMime(mime.type, mime.subtype);
    if (fromMime) {
      if (fromMime.format) return fromMime;
      return { ...fromMime, format: ext ? ext.toUpperCase() : fromMime.format };
    }
  }
  if (ext) return { category: "file", format: ext.toUpperCase() };
  return { category: "unknown", format: "" };
}

/** 列表「类型」列的人类可读标签，例如 image/png → PNG 图片、.docx → Word 文档。 */
export function fileTypeLabel(row: ResourceRecord, t: TFunction): string {
  const { category, format } = describeFileType(row);
  switch (category) {
    case "image":
      return t("system.content.fileType.image", { format });
    case "audio":
      return t("system.content.fileType.audio", { format });
    case "video":
      return t("system.content.fileType.video", { format });
    case "pdf":
      return t("system.content.fileType.pdf");
    case "word":
      return t("system.content.fileType.word");
    case "excel":
      return t("system.content.fileType.excel");
    case "csv":
      return t("system.content.fileType.csv");
    case "ppt":
      return t("system.content.fileType.ppt");
    case "archive":
      return t("system.content.fileType.archive", { format });
    case "text":
      return t("system.content.fileType.text", { format });
    case "code":
      return t("system.content.fileType.code", { format });
    case "file":
      return t("system.content.fileType.file", { format });
    default:
      return t("system.content.fileType.unknown");
  }
}
