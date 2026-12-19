import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Button, Drawer, Modal, Tooltip, type FormInstance } from 'antd';
import { Maximize2, Minimize2, Save, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { FORM_DRAWER_WIDTH } from '@/constants/layout';
import { usePreferencesStore } from '@/stores/preferences';

export interface FormDrawerProps {
  afterClose?: () => void;
  cancelText?: string;
  children: ReactNode;
  confirmLoading?: boolean;
  /**
   * Form instance backing the drawer. Supplying it turns on the unsaved-changes
   * guard: closing with edits in progress asks first instead of throwing them
   * away. Without it the drawer cannot tell an edited form from an untouched
   * one, so it closes silently.
   */
  form?: FormInstance;
  /**
   * Values the drawer opened with. Prefer this over reading the form store:
   * antd 6 marks setFieldsValue as touched, so isFieldsTouched cannot mean
   * "the operator edited something". A change (async detail, option default)
   * refreshes the comparison baseline.
   */
  initialValues?: Record<string, unknown>;
  /** Explicit dirty flag, for drawers whose form is not a single antd Form. */
  dirty?: boolean;
  /** Header icon for the primary action. Defaults to a floppy-disk save icon. */
  okIcon?: ReactNode;
  okText?: string;
  onClose: () => void;
  onOk: () => void | Promise<void>;
  open: boolean;
  /** Unmount the body while closed. Defaults to true so every open remounts its form. */
  destroyOnHidden?: boolean;
  title: ReactNode;
  /** Restored (non-maximized) width. Defaults to 600px. */
  width?: number;
}

/** Stable serialization; undefined / null / '' are treated as the same empty value. */
function valuesSignature(values: unknown): string | null {
  try {
    return (
      JSON.stringify(values, (_key, value: unknown) => {
        if (value === undefined || value === null || value === '') return null;
        if (!value || typeof value !== 'object' || Array.isArray(value)) return value;
        if (typeof (value as { toJSON?: unknown }).toJSON === 'function') return value;
        return Object.fromEntries(
          Object.entries(value).sort(([left], [right]) => left.localeCompare(right)),
        );
      }) ?? null
    );
  } catch {
    return null;
  }
}

/** True when any field differs from the opening baseline. */
function changedFromBaseline(
  current: Record<string, unknown>,
  baseline: Record<string, unknown>,
): boolean {
  // Record metadata may share initialValues but is not registered as an editable field.
  const keys = Object.keys(current);
  const pick = (source: Record<string, unknown>) =>
    Object.fromEntries([...keys].map((key) => [key, source[key]]));
  const left = valuesSignature(pick(baseline));
  const right = valuesSignature(pick(current));
  return left !== null && right !== null && left !== right;
}

/**
 * Create/edit form side drawer. The header puts the title on the left and all
 * actions — close, maximize, then save — as icon buttons on the right, so there
 * is no footer. Closing via the close icon, Esc or a mask click runs the
 * unsaved-changes guard — a prompt appears only when a field actually differs
 * from the value the drawer opened with.
 */
export function FormDrawer({
  afterClose,
  cancelText,
  children,
  confirmLoading = false,
  destroyOnHidden = true,
  dirty,
  form,
  initialValues,
  okIcon,
  okText,
  onClose,
  onOk,
  open,
  title,
  width = FORM_DRAWER_WIDTH,
}: FormDrawerProps) {
  const { t } = useTranslation();
  const okLabel = okText ?? t('common.save');
  const [maximized, setMaximized] = useState(false);
  const maximizeEnabled = usePreferencesStore((state) => state.preferences.custom.enableFormFullscreen);

  useEffect(() => {
    if (!open) setMaximized(false);
  }, [open]);

  // ResourceCrudPage keeps the drawer mounted (destroyOnHidden={false}), so
  // antd retains the body's scroll offset between opens. Without this reset a
  // shorter edit form opens scrolled down and its upper fields look missing.
  useLayoutEffect(() => {
    if (!open) return;
    const body = document.querySelector<HTMLElement>(
      ".form-drawer .ant-drawer-body",
    );
    if (body) body.scrollTop = 0;
  }, [open]);

  // Opening baseline. Prefer initialValues (callers bump it when detail/option
  // defaults land). Fall back to a form-store snapshot. antd 6 marks
  // setFieldsValue as touched, so touch state is never used here.
  const baselineRef = useRef<Record<string, unknown> | null>(null);
  const initialValuesRef = useRef(initialValues);
  initialValuesRef.current = initialValues;
  const initialValuesKey = valuesSignature(initialValues);
  useLayoutEffect(() => {
    if (!open || !form) {
      baselineRef.current = null;
      return;
    }
    const latestInitial = initialValuesRef.current;
    if (latestInitial !== undefined) {
      baselineRef.current = { ...latestInitial };
      return;
    }
    const capture = () => {
      baselineRef.current = {
        ...(form.getFieldsValue(true) as Record<string, unknown>),
      };
    };
    capture();
    const first = valuesSignature(baselineRef.current);
    const timer = window.setTimeout(() => {
      if (first && first !== '{}' && first !== 'null') return;
      capture();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [form, initialValuesKey, open]);

  const hasUnsavedChanges = () => {
    if (dirty !== undefined) return dirty;
    if (!form) return false;
    const baseline = baselineRef.current;
    if (baseline === null) return false;
    // 只比较已注册字段：复用的 form 实例在跨次开关后会残留上一条记录的
    // 元数据键（id、createdAt 等），它们不是可编辑字段，不应算作未保存修改。
    return changedFromBaseline(
      form.getFieldsValue() as Record<string, unknown>,
      baseline,
    );
  };
  // The unload handler outlives a render, so it reads the latest check through
  // a ref instead of a captured closure.
  const unsavedRef = useRef(hasUnsavedChanges);
  unsavedRef.current = hasUnsavedChanges;

  // A refresh or a closed tab bypasses the drawer entirely.
  useEffect(() => {
    if (!open) return;
    const handler = (event: BeforeUnloadEvent) => {
      if (!unsavedRef.current()) return;
      event.preventDefault();
      // Chrome ignores a custom string but still needs returnValue set.
      event.returnValue = '';
    };
    window.addEventListener('beforeunload', handler);
    return () => window.removeEventListener('beforeunload', handler);
  }, [open]);

  const confirmDiscard = () =>
    new Promise<boolean>((resolve) => {
      Modal.confirm({
        title: t('common.unsavedTitle'),
        content: t('common.unsavedDetail'),
        okText: t('common.unsavedLeave'),
        okButtonProps: { danger: true },
        cancelText: t('common.unsavedStay'),
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      });
    });

  const handleClose = async () => {
    if (hasUnsavedChanges()) {
      const leave = await confirmDiscard();
      if (!leave) return;
    }
    setMaximized(false);
    onClose();
  };

  const maximizeLabel = maximized ? t('tabbar.restore') : t('tabbar.maximize');
  const closeLabel = cancelText ?? t('common.close');

  return (
    <Drawer
      afterOpenChange={(nextOpen) => {
        if (!nextOpen) afterClose?.();
      }}
      className="form-drawer"
      closable={false}
      destroyOnHidden={destroyOnHidden}
      // A mask click now closes; handleClose runs the unsaved-changes guard, so an
      // edited form still asks before discarding and an untouched one just closes.
      mask={{ closable: true }}
      onClose={() => void handleClose()}
      open={open}
      placement="right"
      rootClassName={maximized ? 'form-drawer-maximized' : undefined}
      size={maximized ? '100vw' : width}
      title={
        <div className="form-drawer-title">
          <span className="form-drawer-title-text">{title}</span>
          <div className="form-drawer-title-actions">
            <Tooltip title={closeLabel}>
              <Button
                aria-label={closeLabel}
                icon={<X size={16} />}
                type="text"
                onClick={() => void handleClose()}
              />
            </Tooltip>
            {maximizeEnabled ? (
              <Tooltip title={maximizeLabel}>
                <Button
                  aria-label={maximizeLabel}
                  icon={maximized ? <Minimize2 size={15} /> : <Maximize2 size={15} />}
                  type="text"
                  onClick={() => setMaximized((value) => !value)}
                />
              </Tooltip>
            ) : null}
            <Tooltip title={okLabel}>
              <Button
                aria-label={okLabel}
                loading={confirmLoading}
                icon={okIcon ?? <Save size={15} />}
                type="text"
                onClick={() => void onOk()}
              />
            </Tooltip>
          </div>
        </div>
      }
    >
      {children}
    </Drawer>
  );
}
