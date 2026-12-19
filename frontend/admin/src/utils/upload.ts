/**
 * 上传执行层：把弹窗里的单个文件真正提交到 `/api/system/files/upload`。
 *
 * 组件侧只依赖 `UploadFn` 签名，测试可注入替身；默认实现走系统存储接口：
 *   - `fileName` 作为 multipart 的 filename 提交，服务端据此落库
 *     `originalName` 与扩展名校验。
 *   - `onProgress` 接 axios 的 `onUploadProgress` 事件。
 *   - `signal` 用于弹窗里删除条目/关闭弹窗时中断请求。
 *   - `accessType` 不传，由服务端按默认存储配置决定 public/private。
 * 返回服务端文件 id，供弹窗删除条目时同步删除对应文件。
 */
import { apiPost } from "@/api/request";

export interface UploadRequest {
  file: File;
  /** 最终文件名（含扩展名）。 */
  fileName: string;
  onProgress: (percent: number) => void;
  signal?: AbortSignal;
}

export interface UploadResult {
  id?: number;
}

export type UploadFn = (request: UploadRequest) => Promise<UploadResult | void>;

export const uploadFile: UploadFn = async ({
  file,
  fileName,
  onProgress,
  signal,
}: UploadRequest) => {
  const data = new FormData();
  // 第三参覆盖 multipart filename，后端用 header.Filename 作为 originalName。
  data.append("file", file, fileName);
  const result = await apiPost<{ id?: number } | undefined>(
    "/system/files/upload",
    data,
    {
      signal,
      // 错误提示统一由上传弹窗按条目展示，避免请求层再弹一次（如 "Network Error"）。
      silent: true,
      // 大文件上传不受 30s 默认超时限制。
      timeout: 0,
      onUploadProgress: (event) => {
        const total = event.total ?? file.size;
        if (!total) return;
        onProgress(Math.round((event.loaded / total) * 100));
      },
    },
  );
  return { id: typeof result?.id === "number" ? result.id : undefined };
};
