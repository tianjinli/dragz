import {
  cloneElement,
  isValidElement,
  type ReactElement,
  type ReactNode,
} from "react";
import { Form, type FormItemProps } from "antd";
import type { NamePath } from "antd/es/form/interface";
import { hasRichTextContent } from "@/utils/rich-text";

export function formFieldValueEmpty(
  value: unknown,
  options?: { richText?: boolean },
): boolean {
  if (options?.richText) return !hasRichTextContent(value);
  if (value == null) return true;
  if (typeof value === "string") return value.trim() === "";
  if (Array.isArray(value)) return value.length === 0;
  return false;
}

export type FormFieldPlaceholderKind = "input" | "select";

/**
 * Resting placeholders that only repeat the visible field label
 * ("请输入名称" / "请选择角色") are intentionally not generated.
 * Pass an explicit example or keep the control empty; validation errors
 * appear under the control via Ant Design's Form.Item explain row.
 * Field help uses Form.Item `extra` (same style as `.config-form-extra`).
 */
export function formFieldPlaceholder(
  _label?: ReactNode,
  _kind: FormFieldPlaceholderKind = "input",
): string | undefined {
  return undefined;
}

type ControlMeta = {
  acceptsPlaceholder: boolean;
  kind: FormFieldPlaceholderKind;
};

function controlMeta(child: ReactNode): ControlMeta | null {
  if (!isValidElement(child)) return null;
  const type = child.type;
  if (typeof type === "string") {
    if (type === "input" || type === "textarea") {
      return { acceptsPlaceholder: true, kind: "input" };
    }
    if (type === "select") {
      return { acceptsPlaceholder: true, kind: "select" };
    }
    return null;
  }
  if (typeof type !== "function" && typeof type !== "object") return null;
  const namedType = type as { displayName?: string; name?: string };
  const name = namedType.displayName || namedType.name;
  if (
    name === "Input" ||
    name === "TextArea" ||
    name === "Password" ||
    name === "Search" ||
    name === "RichTextEditor" ||
    name === "NumberStepper"
  ) {
    return { acceptsPlaceholder: true, kind: "input" };
  }
  if (
    name === "Select" ||
    name === "TreeSelect" ||
    name === "Cascader" ||
    name === "DatePicker" ||
    name === "RangePicker"
  ) {
    return { acceptsPlaceholder: true, kind: "select" };
  }
  return null;
}

export interface ValidatedFormItemProps extends FormItemProps {
  defaultPlaceholder?: string;
  isEmptyValue?: (value: unknown) => boolean;
  /** Kept for call-site compatibility; resting placeholders are no longer derived. */
  placeholderKind?: FormFieldPlaceholderKind;
  /** @deprecated Errors always render under the control. */
  showErrors?: boolean;
}

function resolveRestingPlaceholder(
  defaultPlaceholder: string | undefined,
  existing: string | undefined,
): string | undefined {
  return defaultPlaceholder ?? existing;
}

/** Form.Item metadata that must not be forwarded onto native or leaf controls. */
function omitFormItemInjectionProps(
  props: Record<string, unknown>,
): Record<string, unknown> {
  const {
    validateFirst: _validateFirst,
    validateTrigger: _validateTrigger,
    rules: _rules,
    name: _name,
    isListField: _isListField,
    fieldKey: _fieldKey,
    meta: _meta,
    errors: _errors,
    warnings: _warnings,
    touched: _touched,
    validating: _validating,
    validated: _validated,
    ...controlProps
  } = props;
  return controlProps;
}

function ValidatedControl({
  children,
  defaultPlaceholder,
  name,
  ...fieldProps
}: {
  children: ReactNode;
  defaultPlaceholder?: string;
  name?: NamePath;
} & Record<string, unknown>) {
  const meta = controlMeta(children);
  const controlProps = omitFormItemInjectionProps(fieldProps);

  if (!isValidElement(children) || !meta?.acceptsPlaceholder) {
    if (!isValidElement(children)) return children;
    return cloneElement(children as ReactElement, controlProps);
  }

  const existing = (children as ReactElement<{ placeholder?: string }>).props
    .placeholder;
  const resting = resolveRestingPlaceholder(defaultPlaceholder, existing);
  // Select-like controls fall back to antd locale copy ("请选择") when
  // placeholder is left unset — force an empty string so the control stays blank.
  const placeholder =
    resting ?? existing ?? (meta.kind === "select" ? "" : undefined);

  // Form.Item injects its store-writing handler into this wrapper (its direct
  // child), and we forward it through `fieldProps`. A linked control (e.g. the
  // translation page, whose fields drive a sibling) also carries its own
  // onChange. Spreading children.props over fieldProps used to drop antd's
  // handler, so typing never reached the form store: the input looked read-only
  // and only the linked field (written via setFieldValue) changed. Keep both,
  // in the same order antd itself uses (store first, then the original handler;
  // see antd/es/form/FormItem/index.js).
  const childOnChange = (
    children as ReactElement<{ onChange?: (...args: unknown[]) => void }>
  ).props.onChange;
  const storeOnChange = (
    controlProps as { onChange?: (...args: unknown[]) => void }
  ).onChange;
  const mergedProps: Record<string, unknown> = {
    ...controlProps,
    ...(children as ReactElement<{ placeholder?: string }>).props,
    placeholder,
  };
  if (childOnChange && storeOnChange) {
    mergedProps.onChange = (...args: unknown[]) => {
      storeOnChange(...args);
      childOnChange(...args);
    };
  }
  return cloneElement(children as ReactElement<any>, mergedProps);
}

/**
 * Form field with validation rules. Resting placeholders are only those set
 * explicitly on the control (examples, keep-unchanged hints); label-echo copy
 * is not invented. Validation messages render in the Form.Item explain row.
 * Field descriptions use `extra` (always visible under the control).
 */
export function ValidatedFormItem({
  children,
  defaultPlaceholder,
  isEmptyValue: _isEmptyValue = formFieldValueEmpty,
  label,
  name,
  placeholderKind: _placeholderKind,
  rules,
  showErrors: _showErrors,
  ...rest
}: ValidatedFormItemProps) {
  const control = (
    <ValidatedControl defaultPlaceholder={defaultPlaceholder} name={name}>
      {children as ReactNode}
    </ValidatedControl>
  );

  return (
    <Form.Item label={label} name={name} rules={rules} validateFirst {...rest}>
      {control}
    </Form.Item>
  );
}
