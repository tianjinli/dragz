import { Alert, Button, Modal, Tooltip, Typography, message } from "antd";
import { Copy } from "lucide-react";
import { useTranslation } from "react-i18next";
import { inviteLink } from "@/api/lifecycle";

export interface InviteIssuedModalProps {
  token?: string;
  open: boolean;
  onClose: () => void;
}

/** One-time invite link dialog shared by member invite and platform create. */
export function InviteIssuedModal({ token, open, onClose }: InviteIssuedModalProps) {
  const { t } = useTranslation();
  const link = token ? inviteLink(token) : "";

  const copy = async () => {
    if (!link) return;
    try {
      await navigator.clipboard.writeText(link);
      void message.success(t("system.members.linkCopied"));
    } catch {
      void message.error(t("system.members.copyFailed"));
    }
  };

  return (
    <Modal
      footer={
        <Button type="primary" onClick={onClose}>
          {t("common.close")}
        </Button>
      }
      open={open}
      title={t("system.members.inviteCreated")}
      onCancel={onClose}
    >
      <Alert
        showIcon
        description={t("system.members.inviteTokenWarning")}
        style={{ marginBottom: 16 }}
        type="warning"
      />
      <Typography.Paragraph copyable={{ text: link }} code>
        {link}
      </Typography.Paragraph>
    </Modal>
  );
}
