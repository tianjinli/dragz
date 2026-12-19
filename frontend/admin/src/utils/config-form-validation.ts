import type { TFunction } from "i18next";

export function isConfigFieldRequired(
  key: string,
  options: {
    noRequiredKeys: ReadonlySet<string>;
    valueType: string;
  },
): boolean {
  if (options.valueType === "boolean") return false;
  if (key === "mail.smtp.testTo") return false;
  return !options.noRequiredKeys.has(key);
}

export function configNumberBounds(key: string): { min?: number; max?: number } {
  if (key === "mail.smtp.port") return { min: 1, max: 65535 };
  if (key === "security.inviteTtlHours") return { min: 1, max: 720 };
  if (key === "system.scheduledPurgeDays") return { min: 1, max: 730 };
  if (key === "notice.revokeWindowMinutes") return { min: 0, max: 525600 };
  return { min: 0, max: undefined };
}

export function validateConfigFieldValue(
  key: string,
  value: string,
  options: {
    label: string;
    valueType: string;
    isSecret: boolean;
    required: boolean;
    t: TFunction;
  },
): string | undefined {
  const { label, valueType, isSecret, required, t } = options;
  if (!required) return undefined;

  if (isSecret) {
    // Secrets are optional. An empty string is a real value and clears the secret.
    return undefined;
  }

  if (valueType === "number") {
    if (value.trim() === "") return t("crud.requiredField", { label });
    const num = Number(value);
    if (!Number.isFinite(num)) return t("crud.requiredField", { label });
    const bounds = configNumberBounds(key);
    if (bounds.min != null && num < bounds.min) {
      return t("validation.configNumberMin", { label, min: bounds.min });
    }
    if (bounds.max != null && num > bounds.max) {
      return t("validation.configNumberMax", { label, max: bounds.max });
    }
    return undefined;
  }

  if (value.trim() === "") return t("crud.requiredField", { label });
  return undefined;
}