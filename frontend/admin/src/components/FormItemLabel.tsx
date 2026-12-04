import {
  cloneElement,
  isValidElement,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactElement,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { Form, type FormItemProps } from "antd";
import type { NamePath } from "antd/es/form/interface";
import { CircleHelp } from "lucide-react";
import i18n from "@/i18n";
import { hasRichTextContent } from "@/utils/rich-text";

export const FORM_FIELD_HINT_TOOLTIP_CLASS = "form-field-hint-tooltip";

const HINT_GAP = 8;
const HINT_EDGE = 12;

type HintPlacement = { top: number; left: number; side: "top" | "bottom" };

/**
 * Position the popup in viewport coordinates. It is portaled to <body>, so
 * fixed positioning is safe and independent of any ancestor's overflow or
 * stacking context. Flip above the trigger when there is not enough room
 * below, and clamp horizontally so long hints never leave the viewport.
 */
function placeHint(anchor: DOMRect, popup: DOMRect): HintPlacement {
  const viewW = window.innerWidth;
  const viewH = window.innerHeight;
  const width = popup.width;
  const height = popup.height;
  const left = Math.max(
    HINT_EDGE,
    Math.min(anchor.left + anchor.width / 2 - width / 2, viewW - width - HINT_EDGE),
  );
  const below = anchor.bottom + HINT_GAP;
  const above = anchor.top - HINT_GAP - height;
  let side: HintPlacement["side"] = "bottom";
  let top = below;
  if (below + height > viewH - HINT_EDGE) {
    if (above >= HINT_EDGE) {
      side = "top";
      top = above;
    } else {
      top = Math.max(HINT_EDGE, viewH - height - HINT_EDGE);
    }
  }
  return { top, left, side };
}

/**
 * Field hint rendered as a hover/focus/click disclosure. The popup goes to
 * <body> through a portal: form labels are `nowrap; overflow:hidden` and live
 * inside drawers/modals, so an inline absolutely-positioned bubble used to be
 * clipped or covered by neighbouring controls.
 */
export function FormFieldHintDisclosure({ hint }: { hint: string }) {
  const [open, setOpen] = useState(false);
  const [placement, setPlacement] = useState<HintPlacement | null>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const popupRef = useRef<HTMLDivElement>(null);
  const closeTimer = useRef<number | undefined>(undefined);

  const cancelClose = useCallback(() => {
    if (closeTimer.current !== undefined) {
      window.clearTimeout(closeTimer.current);
      closeTimer.current = undefined;
    }
  }, []);

  // Small grace period keeps the popup alive while the pointer travels from
  // the icon to the popup itself.
  const scheduleClose = useCallback(() => {
    cancelClose();
    closeTimer.current = window.setTimeout(() => setOpen(false), 140);
  }, [cancelClose]);

  useEffect(() => cancelClose, [cancelClose]);

  useLayoutEffect(() => {
    if (!open) {
      setPlacement(null);
      return;
    }
    const update = () => {
      const trigger = triggerRef.current;
      const popup = popupRef.current;
      if (trigger && popup) {
        setPlacement(placeHint(trigger.getBoundingClientRect(), popup.getBoundingClientRect()));
      }
    };
    update();
    window.addEventListener("resize", update);
    window.addEventListener("scroll", update, true);
    return () => {
      window.removeEventListener("resize", update);
      window.removeEventListener("scroll", update, true);
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open]);

  const popup =
    open && typeof document !== "undefined"
      ? createPortal(
          <div
            className={FORM_FIELD_HINT_TOOLTIP_CLASS}
            data-placement={placement?.side ?? "bottom"}
            onMouseEnter={cancelClose}
            onMouseLeave={scheduleClose}
            ref={popupRef}
            role="tooltip"
            style={{
              left: placement?.left ?? 0,
              position: "fixed",
              top: placement?.top ?? 0,
              visibility: placement ? "visible" : "hidden",
            }}
          >
            {hint}
          </div>,
          document.body,
        )
      : null;

  return (
    <>
      <button
        aria-label={i18n.t("crud.fieldHint")}
        className="form-label-hint"
        onClick={(event) => {
          // The icon sits inside the field label; don't let it focus the input.
          event.preventDefault();
          event.stopPropagation();
          cancelClose();
          setOpen((current) => !current);
        }}
        onBlur={scheduleClose}
        onFocus={() => {
          cancelClose();
          setOpen(true);
        }}
        onMouseEnter={() => {
          cancelClose();
          setOpen(true);
        }}
        onMouseLeave={scheduleClose}
        ref={triggerRef}
        type="button"
      >
        <CircleHelp aria-hidden className="form-label-hint-icon" size={14} />
      </button>
      {popup}
    </>
  );
}

/** Ant Design Form.Item tooltip config for field validation / format hints. */
export function formFieldTooltip(
  hint?: string,
): FormItemProps["tooltip"] {
  if (!hint) return undefined;
  return {
    // Real UX lives in the disclosure icon; suppress antd's wrapper popup.
    title: "",
    icon: <FormFieldHintDisclosure hint={hint} />,
    trigger: [],
  };
}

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
 * Label-based resting placeholder: 请输入{label} / 请选择{label}
 * (or the locale equivalent). Returns undefined when label is not a plain string.
 */
export function formFieldPlaceholder(
  label: ReactNode | undefined,
  kind: FormFieldPlaceholderKind = "input",
): string | undefined {
  if (typeof label !== "string" || !label.trim()) return undefined;
  return i18n.t(
    kind === "select"
      ? "common.selectPlaceholder"
      : "common.inputPlaceholder",
    { label },
  );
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
  /** Force placeholder kind when auto-deriving from label (defaults from control). */
  placeholderKind?: FormFieldPlaceholderKind;
  /**
   * Keep Ant Design's inline error line under the control. Defaults to false:
   * the resting placeholder carries the message instead. Pages that must not
   * hide why a value was rejected (a non-empty but invalid value has no
   * placeholder to carry it) opt in.
   */
  showErrors?: boolean;
}

function resolveRestingPlaceholder(
  defaultPlaceholder: string | undefined,
  existing: string | undefined,
  label: ReactNode | undefined,
  kind: FormFieldPlaceholderKind,
): string | undefined {
  return (
    defaultPlaceholder ??
    existing ??
    formFieldPlaceholder(label, kind)
  );
}

function ValidatedControl({
  children,
  defaultPlaceholder,
  isEmptyValue,
  label,
  name,
  placeholderKind,
  swapErrorIntoPlaceholder,
  ...fieldProps
}: {
  children: ReactNode;
  defaultPlaceholder?: string;
  isEmptyValue: (value: unknown) => boolean;
  label?: ReactNode;
  name?: NamePath;
  placeholderKind?: FormFieldPlaceholderKind;
  swapErrorIntoPlaceholder: boolean;
} & Record<string, unknown>) {
  const form = Form.useFormInstance();
  // Keep hook order stable even when name is absent (rare; still inject resting placeholder).
  Form.useWatch(name ?? [], form);
  const { errors: statusErrors } = Form.Item.useStatus();
  const errors = swapErrorIntoPlaceholder ? statusErrors : [];
  const hasError = errors.length > 0;
  const value =
    name !== undefined ? form.getFieldValue(name) : undefined;
  const empty = isEmptyValue(value);
  const errorMessage = errors[0];
  const meta = controlMeta(children);

  if (!isValidElement(children) || !meta?.acceptsPlaceholder) {
    if (!isValidElement(children)) return children;
    return cloneElement(children as ReactElement, fieldProps);
  }

  const existing = (children as ReactElement<{ placeholder?: string }>).props
    .placeholder;
  const resting = resolveRestingPlaceholder(
    defaultPlaceholder,
    existing,
    label,
    placeholderKind ?? meta.kind,
  );
  const placeholder =
    swapErrorIntoPlaceholder && hasError && empty && errorMessage
      ? errorMessage
      : resting;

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
    fieldProps as { onChange?: (...args: unknown[]) => void }
  ).onChange;
  const mergedProps: Record<string, unknown> = {
    ...fieldProps,
    ...(children as ReactElement<{ placeholder?: string }>).props,
    placeholder: placeholder ?? existing,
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
 * Form field with validation rules: suppresses Ant Design's bottom error text
 * and surfaces empty/required messages via the control placeholder instead.
 * When no explicit placeholder is set, derives 请输入/请选择{label} from the label.
 * `showErrors` opts out of the swap and renders the normal error line.
 */
export function ValidatedFormItem({
  children,
  defaultPlaceholder,
  isEmptyValue = formFieldValueEmpty,
  label,
  name,
  placeholderKind,
  rules,
  showErrors = false,
  ...rest
}: ValidatedFormItemProps) {
  const hasRules = Array.isArray(rules)
    ? rules.length > 0
    : rules !== undefined;
  const swapErrorIntoPlaceholder = hasRules && name !== undefined && !showErrors;

  const control = (
    <ValidatedControl
      defaultPlaceholder={defaultPlaceholder}
      isEmptyValue={isEmptyValue}
      label={label}
      name={name}
      placeholderKind={placeholderKind}
      swapErrorIntoPlaceholder={swapErrorIntoPlaceholder}
    >
      {children as ReactNode}
    </ValidatedControl>
  );

  if (!swapErrorIntoPlaceholder) {
    return (
      <Form.Item label={label} name={name} rules={rules} {...rest}>
        {control}
      </Form.Item>
    );
  }

  return (
    <Form.Item
      {...rest}
      className={["form-item-validated", rest.className].filter(Boolean).join(" ")}
      help=""
      label={label}
      name={name}
      rules={rules}
    >
      {control}
    </Form.Item>
  );
}
