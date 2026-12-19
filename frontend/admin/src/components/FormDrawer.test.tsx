import { useEffect, useState } from 'react';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Form, Input, Modal } from 'antd';
import '@/i18n';
import { FormDrawer } from './FormDrawer';

// Modal.confirm renders imperatively into its own container, which testing-library's
// cleanup() does not unmount; destroy it so a leaked dialog can't bleed into the next test.
afterEach(() => {
  cleanup();
  Modal.destroyAll();
});

function DrawerWithForm({ onClose }: { onClose: () => void }) {
  const [form] = Form.useForm();
  const initialValues = { name: '' };
  return (
    <FormDrawer
      form={form}
      initialValues={initialValues}
      onClose={onClose}
      onOk={() => undefined}
      open
      title="编辑"
    >
      <Form form={form} initialValues={initialValues}>
        <Form.Item label="名称" name="name">
          <Input />
        </Form.Item>
      </Form>
    </FormDrawer>
  );
}

/** An edit drawer: the form opens with the record's values already filled in. */
function DrawerWithPrefilledForm({ onClose }: { onClose: () => void }) {
  const [form] = Form.useForm();
  const initialValues = { name: '原值' };
  return (
    <FormDrawer
      form={form}
      initialValues={initialValues}
      onClose={onClose}
      onOk={() => undefined}
      open
      title="编辑"
    >
      <Form form={form} initialValues={initialValues}>
        <Form.Item label="名称" name="name">
          <Input />
        </Form.Item>
      </Form>
    </FormDrawer>
  );
}

function DrawerWithRecordMetadata({ onClose }: { onClose: () => void }) {
  const [form] = Form.useForm();
  const initialValues = { id: 10, name: '原值', createdAt: '2026-11-30 10:00:00' };
  return (
    <FormDrawer
      form={form}
      initialValues={initialValues}
      onClose={onClose}
      onOk={() => undefined}
      open
      title="编辑"
    >
      <Form form={form} initialValues={initialValues}>
        <Form.Item label="名称" name="name">
          <Input />
        </Form.Item>
      </Form>
    </FormDrawer>
  );
}

function DrawerWithAsyncDetails({ onClose }: { onClose: () => void }) {
  const [form] = Form.useForm();
  const [values, setValues] = useState({ name: '列表值' });
  useEffect(() => {
    const timer = window.setTimeout(() => {
      const detail = { name: '详情值' };
      setValues(detail);
      form.setFieldsValue(detail);
    }, 0);
    return () => window.clearTimeout(timer);
  }, [form]);
  return (
    <FormDrawer
      form={form}
      initialValues={values}
      onClose={onClose}
      onOk={() => undefined}
      open
      title="编辑"
    >
      <Form form={form} initialValues={values}>
        <Form.Item label="名称" name="name">
          <Input />
        </Form.Item>
      </Form>
    </FormDrawer>
  );
}

function DrawerWithTwoFields({ onClose }: { onClose: () => void }) {
  const [form] = Form.useForm();
  const initialValues = { name: '原值', remark: '原备注' };
  return (
    <FormDrawer
      form={form}
      initialValues={initialValues}
      onClose={onClose}
      onOk={() => undefined}
      open
      title="编辑"
    >
      <Form form={form} initialValues={initialValues}>
        <Form.Item label="名称" name="name">
          <Input />
        </Form.Item>
        <Form.Item label="备注" name="remark">
          <Input />
        </Form.Item>
      </Form>
    </FormDrawer>
  );
}

/** Mimics ResourceCrudPage adopting a Segmented/select default after options load. */
function DrawerWithLateProgrammaticFill({ onClose }: { onClose: () => void }) {
  const [form] = Form.useForm();
  const [values, setValues] = useState<Record<string, unknown>>({ name: '', type: undefined });
  useEffect(() => {
    const timer = window.setTimeout(() => {
      const next = { name: '', type: 'catalog' };
      form.setFieldValue('type', 'catalog');
      setValues(next);
    }, 0);
    return () => window.clearTimeout(timer);
  }, [form]);
  return (
    <FormDrawer
      form={form}
      initialValues={values}
      onClose={onClose}
      onOk={() => undefined}
      open
      title="新增"
    >
      <Form form={form} initialValues={values}>
        <Form.Item label="名称" name="name">
          <Input />
        </Form.Item>
        <Form.Item label="类型" name="type">
          <Input />
        </Form.Item>
      </Form>
    </FormDrawer>
  );
}

function ControlledDrawer({ onClosed }: { onClosed: () => void }) {
  const [open, setOpen] = useState(true);
  return (
    <FormDrawer
      afterClose={onClosed}
      destroyOnHidden={false}
      onClose={() => setOpen(false)}
      onOk={() => undefined}
      open={open}
      title="编辑"
    >
      <div>form body</div>
    </FormDrawer>
  );
}

describe('FormDrawer', () => {
  it('keeps the body mounted through closing and runs afterClose', async () => {
    const onClosed = vi.fn();
    render(<ControlledDrawer onClosed={onClosed} />);

    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect(screen.getByText('form body')).toBeInTheDocument();
    await waitFor(() => expect(onClosed).toHaveBeenCalledTimes(1));
  });

  it('puts close + maximize + save right of the title, with no footer', () => {
    const onClose = vi.fn();
    const onOk = vi.fn();
    render(
      <FormDrawer onClose={onClose} onOk={onOk} open title="新增用户">
        <div>form body</div>
      </FormDrawer>,
    );

    expect(screen.getByText('新增用户')).toBeInTheDocument();
    expect(screen.getByText('form body')).toBeInTheDocument();
    // Title first, then the action icons: the save icon sits on the right.
    const header = document.querySelector('.form-drawer-title');
    expect(header?.children[0]).toHaveClass('form-drawer-title-text');
    expect(header?.children[1]).toHaveClass('form-drawer-title-actions');
    // Header action icons.
    expect(screen.getByRole('button', { name: '关闭' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '最大化' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /保\s*存/ })).toBeInTheDocument();
    // The built-in drawer close is replaced by our own icon, and there is no footer.
    expect(document.querySelector('.ant-drawer-close')).toBeNull();
    expect(document.querySelector('.ant-drawer-footer')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    expect(onClose).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));
    expect(onOk).toHaveBeenCalledTimes(1);
  });

  it('toggles maximize and restore labels', () => {
    render(
      <FormDrawer onClose={() => undefined} onOk={() => undefined} open title="编辑">
        body
      </FormDrawer>,
    );

    fireEvent.click(screen.getByRole('button', { name: '最大化' }));
    expect(screen.getByRole('button', { name: '还原' })).toBeInTheDocument();
    expect(document.querySelector('.form-drawer-maximized')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: '还原' }));
    expect(screen.getByRole('button', { name: '最大化' })).toBeInTheDocument();
    expect(document.querySelector('.form-drawer-maximized')).toBeNull();
  });

  it('closes an untouched form without asking', () => {
    const onClose = vi.fn();
    render(<DrawerWithForm onClose={onClose} />);

    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect(screen.queryByText('放弃未保存的修改？')).toBeNull();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('asks before discarding edits, and stays open when the operator declines', async () => {
    const onClose = vi.fn();
    render(<DrawerWithForm onClose={onClose} />);

    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '改了一半' } });
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect((await screen.findAllByText('放弃未保存的修改？')).length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole('button', { name: /继\s*续\s*编\s*辑/ }));

    await waitFor(() => expect(onClose).not.toHaveBeenCalled());
  });

  it('closes an edited form once the operator confirms the discard', async () => {
    const onClose = vi.fn();
    render(<DrawerWithForm onClose={onClose} />);

    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '改了一半' } });
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    fireEvent.click(await screen.findByRole('button', { name: /放\s*弃\s*修\s*改/ }));

    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });

  it('keeps the opening baseline when an edit happens before the delayed capture', async () => {
    const onClose = vi.fn();
    render(<DrawerWithForm onClose={onClose} />);

    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '改了一半' } });
    await new Promise((resolve) => setTimeout(resolve, 0));
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect((await screen.findAllByText('放弃未保存的修改？')).length).toBeGreaterThan(0);
    await waitFor(() => expect(onClose).not.toHaveBeenCalled());
  });

  it('closes an untouched form on a mask click without asking', () => {
    const onClose = vi.fn();
    render(<DrawerWithForm onClose={onClose} />);

    const mask = document.querySelector('.ant-drawer-mask');
    expect(mask).not.toBeNull();
    fireEvent.click(mask!);

    expect(screen.queryByText('放弃未保存的修改？')).toBeNull();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('asks before discarding when the mask is clicked on an edited form', async () => {
    const onClose = vi.fn();
    render(<DrawerWithForm onClose={onClose} />);

    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '改了一半' } });
    const mask = document.querySelector('.ant-drawer-mask');
    fireEvent.click(mask!);

    expect((await screen.findAllByText('放弃未保存的修改？')).length).toBeGreaterThan(0);
    await waitFor(() => expect(onClose).not.toHaveBeenCalled());
  });

  it('closes a pre-filled but untouched form without asking', () => {
    const onClose = vi.fn();
    render(<DrawerWithPrefilledForm onClose={onClose} />);

    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect(screen.queryByRole('button', { name: /继\s*续\s*编\s*辑/ })).toBeNull();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('ignores record metadata when comparing an untouched form to its baseline', () => {
    const onClose = vi.fn();
    render(<DrawerWithRecordMetadata onClose={onClose} />);

    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect(screen.queryByText('放弃未保存的修改？')).toBeNull();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('does not ask when a field is changed back to its original value', async () => {
    const onClose = vi.fn();
    render(<DrawerWithPrefilledForm onClose={onClose} />);
    // Let the drawer snapshot the values it opened with (captured on the next
    // task, after the child Form applies initialValues).
    await new Promise((resolve) => setTimeout(resolve, 0));

    const input = screen.getByLabelText('名称');
    fireEvent.change(input, { target: { value: '改了一半' } });
    fireEvent.change(input, { target: { value: '原值' } });
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect(screen.queryByText('放弃未保存的修改？')).toBeNull();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('refreshes the baseline when edit details arrive after the drawer opens', async () => {
    const onClose = vi.fn();
    render(<DrawerWithAsyncDetails onClose={onClose} />);

    const input = await screen.findByLabelText('名称');
    await waitFor(() => expect(input).toHaveValue('详情值'));
    await new Promise((resolve) => setTimeout(resolve, 0));
    fireEvent.change(input, { target: { value: '临时修改' } });
    fireEvent.change(input, { target: { value: '详情值' } });
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(screen.queryByText('放弃未保存的修改？')).toBeNull();
  });

  it('asks when any field still differs from its initial value', async () => {
    const onClose = vi.fn();
    render(<DrawerWithTwoFields onClose={onClose} />);
    await new Promise((resolve) => setTimeout(resolve, 0));

    const name = screen.getByLabelText('名称');
    fireEvent.change(name, { target: { value: '临时修改' } });
    fireEvent.change(name, { target: { value: '原值' } });
    fireEvent.change(screen.getByLabelText('备注'), { target: { value: '新备注' } });
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect((await screen.findAllByText('放弃未保存的修改？')).length).toBeGreaterThan(0);
    await waitFor(() => expect(onClose).not.toHaveBeenCalled());
  });

  it('treats post-open programmatic fills as the baseline, not as edits', async () => {
    const onClose = vi.fn();
    render(<DrawerWithLateProgrammaticFill onClose={onClose} />);

    await waitFor(() => expect(screen.getByLabelText('类型')).toHaveValue('catalog'));
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect(screen.queryByText('放弃未保存的修改？')).toBeNull();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('does not ask after a late fill when the operator edits then restores a field', async () => {
    const onClose = vi.fn();
    render(<DrawerWithLateProgrammaticFill onClose={onClose} />);

    await waitFor(() => expect(screen.getByLabelText('类型')).toHaveValue('catalog'));
    const name = screen.getByLabelText('名称');
    fireEvent.change(name, { target: { value: '临时' } });
    fireEvent.change(name, { target: { value: '' } });
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect(screen.queryByText('放弃未保存的修改？')).toBeNull();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('asks when a field still differs after a late programmatic fill', async () => {
    const onClose = vi.fn();
    render(<DrawerWithLateProgrammaticFill onClose={onClose} />);

    await waitFor(() => expect(screen.getByLabelText('类型')).toHaveValue('catalog'));
    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '改了' } });
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect((await screen.findAllByText('放弃未保存的修改？')).length).toBeGreaterThan(0);
    await waitFor(() => expect(onClose).not.toHaveBeenCalled());
  });

  it('scrolls back to the top when a kept-mounted drawer is reopened for editing', () => {
    function ToggleDrawer() {
      const [open, setOpen] = useState(true);
      return (
        <>
          <button type="button" onClick={() => setOpen(false)}>收起</button>
          <button type="button" onClick={() => setOpen(true)}>再编辑</button>
          <FormDrawer
            destroyOnHidden={false}
            form={undefined}
            onClose={() => setOpen(false)}
            onOk={() => undefined}
            open={open}
            title="编辑"
          >
            <div style={{ height: 1000 }}>长表单</div>
          </FormDrawer>
        </>
      );
    }

    render(<ToggleDrawer />);
    const body = document.querySelector<HTMLElement>('.form-drawer .ant-drawer-body');
    expect(body).not.toBeNull();
    body!.scrollTop = 240;

    fireEvent.click(screen.getByRole('button', { name: '收起' }));
    fireEvent.click(screen.getByRole('button', { name: '再编辑' }));

    expect(body!.scrollTop).toBe(0);
  });
});
