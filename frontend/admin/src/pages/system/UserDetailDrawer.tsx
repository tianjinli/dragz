import { useTranslation } from "react-i18next";
import { Descriptions, Space, Tag } from "antd";
import {
  storageFileContentUrl,
  type ResourceRecord,
  type UserSocialBinding,
} from "@/api/system";
import type { MemberAccountDetail } from "@/api/member";
import { RecordDetailDrawer } from "@/components/RecordDetailDrawer";
import { UserAvatarCell } from "@/components/UserAvatar";
import { formatDateTime } from "@/utils/format-time";
import { SocialBindingCards } from "./SocialBindingCards";

// Read-only account detail drawer shared by the platform user and platform
// member consoles: the account profile first, then its social bindings as a
// titled block. Both consoles use the same layout and field set.
export function UserDetailDrawer({
  detail,
  genderNumberLabelMap,
  loading,
  open,
  onClose,
}: {
  detail: ResourceRecord | MemberAccountDetail | null;
  genderNumberLabelMap?: Record<number, string>;
  loading: boolean;
  open: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const record = detail as ResourceRecord | null;
  const bindings = Array.isArray(record?.socialBindings)
    ? (record?.socialBindings as UserSocialBinding[])
    : [];
  const gender = Number(record?.gender ?? 0);
  const genderLabel =
    genderNumberLabelMap?.[gender] ??
    (gender === 1
      ? t("system.users.genderMale")
      : gender === 2
        ? t("system.users.genderFemale")
        : t("system.users.genderSecret"));
  const avatarFileId = Number(record?.avatarFileId) || 0;
  const text = (value: unknown) => String(value ?? "").trim() || "—";
  return (
    <RecordDetailDrawer
      loading={loading}
      open={open}
      title={t("system.users.userDetail")}
      onClose={onClose}
    >
      {record ? (
        <Space orientation="vertical" size={16} style={{ width: "100%" }}>
          <Descriptions column={2} bordered size="small">
            <Descriptions.Item label={t("system.users.avatar")}>
              <UserAvatarCell
                name={String(record.nickname || record.username || "")}
                src={
                  avatarFileId
                    ? storageFileContentUrl(avatarFileId)
                    : undefined
                }
              />
            </Descriptions.Item>
            <Descriptions.Item label={t("system.security.account")}>
              {text(record.username)}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.security.nickname")}>
              {text(record.nickname)}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.users.gender")}>
              {genderLabel}
            </Descriptions.Item>
            <Descriptions.Item label={t("pages.profile.mobile")}>
              {text(record.mobile)}
            </Descriptions.Item>
            <Descriptions.Item label={t("pages.profile.email")}>
              {text(record.email)}
            </Descriptions.Item>
            <Descriptions.Item label={t("common.status")}>
              {typeof record.enabled === "boolean" ? (
                record.enabled ? (
                  <Tag color="success">{t("common.enabled")}</Tag>
                ) : (
                  <Tag color="error">{t("common.disabled")}</Tag>
                )
              ) : (
                "—"
              )}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.org.department")}>
              {text(record.departmentName)}
            </Descriptions.Item>
            <Descriptions.Item label={t("pages.profile.role")}>
              {text(record.roleNames)}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.org.position")}>
              {text(record.positionNames)}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.users.membershipCount")}>
              {Number(record.membershipCount) || 0}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.security.lastLoginAt")}>
              {record.lastLoginAt
                ? formatDateTime(String(record.lastLoginAt))
                : "—"}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.users.lastLoginIp")}>
              {text(record.lastLoginIp)}
            </Descriptions.Item>
            <Descriptions.Item label={t("common.createdAt")}>
              {record.createdAt
                ? formatDateTime(String(record.createdAt))
                : "—"}
            </Descriptions.Item>
            <Descriptions.Item label={t("common.remark")}>
              {text(record.remark)}
            </Descriptions.Item>
          </Descriptions>
          <SocialBindingCards bindings={bindings} handleStyle="@" />
        </Space>
      ) : null}
    </RecordDetailDrawer>
  );
}
