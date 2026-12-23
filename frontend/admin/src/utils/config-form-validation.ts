import type { TFunction } from "i18next";

export function isConfigFieldRequired(
  key: string,
  options: {
    noRequiredKeys: ReadonlySet<string>;
    valueType: string;
    /** Declarative required flag from a plugin's Meta declaration. */
    required?: boolean;
  },
): boolean {
  if (options.valueType === "boolean") return false;
  if (options.required != null) return options.required;
  return !options.noRequiredKeys.has(key);
}

export function configNumberBounds(
  key: string,
  declared?: { min?: number | null; max?: number | null },
): { min?: number; max?: number } {
  if (declared?.min != null || declared?.max != null) {
    return { min: declared.min ?? undefined, max: declared.max ?? undefined };
  }
  if (key === "mail.smtp.port") return { min: 1, max: 65535 };
  if (key === "security.inviteTtlHours") return { min: 1, max: 720 };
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
    /** Declarative bounds override the core key hard-coding. */
    bounds?: { min?: number; max?: number };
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
    const bounds = options.bounds ?? configNumberBounds(key);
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