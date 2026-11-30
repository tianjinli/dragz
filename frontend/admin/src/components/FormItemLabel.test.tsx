import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Button, Form, Input, Select } from 'antd';
import {
  FORM_FIELD_HINT_TOOLTIP_CLASS,
  formFieldPlaceholder,
  formFieldTooltip,
  ValidatedFormItem,
} from './FormItemLabel';

function Fixture() {
  const [form] = Form.useForm();
  return (
    <Form form={form} onFinish={() => undefined}>
      <ValidatedFormItem
        defaultPlaceholder="默认提示"
        label="名称"
        name="name"
        rules={[{ required: true, message: '请输入名称' }]}
      >
        <Input id="name" placeholder="默认提示" />
      </ValidatedFormItem>
      <Button htmlType="submit" type="primary">
        保存
      </Button>
    </Form>
  );
}

function AutoDeriveFixture() {
  const [form] = Form.useForm();
  return (
    <Form form={form} onFinish={() => undefined}>
      <ValidatedFormItem label="姓名" name="displayName">
        <Input id="displayName" />
      </ValidatedFormItem>
      <ValidatedFormItem label="角色" name="roleIds" placeholderKind="select">
        <Select id="roleIds" mode="multiple" options={[]} />
      </ValidatedFormItem>
      <Button htmlType="submit" type="primary">
        保存
      </Button>
    </Form>
  );
}

describe('formFieldPlaceholder', () => {
  it('builds 请输入 / 请选择 from the label', () => {
    expect(formFieldPlaceholder('账号', 'input')).toBe('请输入账号');
    expect(formFieldPlaceholder('角色', 'select')).toBe('请选择角色');
  });
});

describe('formFieldTooltip', () => {
  afterEach(cleanup);

  it('uses a native disclosure icon and suppresses the antd wrapper popup', () => {
    const config = formFieldTooltip('第一行\n第二行');
    expect(config).toMatchObject({
      title: '',
      trigger: [],
    });
    expect(config?.icon).toBeTruthy();
    expect(formFieldTooltip()).toBeUndefined();
  });

  it('shows the whole hint in a body portal on hover, clear of the form label', async () => {
    render(
      <Form>
        <Form.Item label="路由路径" name="routePath" tooltip={formFieldTooltip('以 https:// 开头\n第二行说明')}>
          <Input id="routePath" />
        </Form.Item>
      </Form>,
    );
    const trigger = screen.getByRole('button', { name: '字段说明' });
    expect(document.querySelector(`.${FORM_FIELD_HINT_TOOLTIP_CLASS}`)).toBeNull();
    fireEvent.mouseEnter(trigger);
    await waitFor(() => {
      const tip = document.querySelector(`.${FORM_FIELD_HINT_TOOLTIP_CLASS}`);
      expect(tip).not.toBeNull();
      expect(tip?.parentElement).toBe(document.body);
      expect(tip).toHaveAttribute('role', 'tooltip');
      expect(tip?.textContent).toContain('https://');
      expect(tip?.textContent).toContain('第二行说明');
    });
    fireEvent.mouseLeave(trigger);
    await waitFor(() => {
      expect(document.querySelector(`.${FORM_FIELD_HINT_TOOLTIP_CLASS}`)).toBeNull();
    }, { timeout: 1000 });
  });

  it('toggles the hint on click for touch and keyboard users', async () => {
    render(
      <Form>
        <Form.Item label="路由路径" name="routePath" tooltip={formFieldTooltip('以 https:// 开头')}>
          <Input id="routePath" />
        </Form.Item>
      </Form>,
    );
    const trigger = screen.getByRole('button', { name: '字段说明' });
    fireEvent.click(trigger);
    await waitFor(() => {
      expect(document.querySelector(`.${FORM_FIELD_HINT_TOOLTIP_CLASS}`)?.textContent).toContain('https://');
    });
    fireEvent.click(trigger);
    await waitFor(() => {
      expect(document.querySelector(`.${FORM_FIELD_HINT_TOOLTIP_CLASS}`)).toBeNull();
    });
  });
});

describe('ValidatedFormItem', () => {
  afterEach(cleanup);

  it('puts empty required errors in the placeholder and hides bottom explain text', async () => {
    render(<Fixture />);
    fireEvent.submit(document.querySelector('form')!);

    await waitFor(() => {
      // antd v6 mounts an empty explain node for `help=""`; CSS
      // (.form-item-validated) hides the row, and no error text leaks into DOM.
      const explain = document.querySelector('.ant-form-item-explain-error');
      expect(explain?.textContent ?? '').toBe('');
      expect(document.getElementById('name')).toHaveAttribute('placeholder', '请输入名称');
    });
  });

  it('shows the error line and keeps the resting placeholder when showErrors is on', async () => {
    render(
      <Form>
        <ValidatedFormItem
          defaultPlaceholder="请输入手机号"
          label="手机号"
          name="mobile"
          rules={[
            {
              validator: (_rule, value) =>
                String(value ?? '').length === 11
                  ? Promise.resolve()
                  : Promise.reject(new Error('请输入 11 位中国大陆手机号')),
            },
          ]}
          showErrors
        >
          <Input id="mobile" />
        </ValidatedFormItem>
      </Form>,
    );
    const input = document.getElementById('mobile')!;
    // A non-empty but invalid value has no placeholder slot for the message.
    fireEvent.change(input, { target: { value: '123' } });

    await waitFor(() =>
      expect(
        document.querySelector('.ant-form-item-explain-error')?.textContent,
      ).toBe('请输入 11 位中国大陆手机号'),
    );
    expect(input).toHaveAttribute('placeholder', '请输入手机号');
  });

  it('auto-derives resting placeholders from the field label', () => {    render(<AutoDeriveFixture />);
    expect(document.getElementById('displayName')).toHaveAttribute(
      'placeholder',
      '请输入姓名',
    );
    expect(screen.getByText('请选择角色')).toBeInTheDocument();
  });

  it('keeps both antd store sync and the control onChange when the child has one', async () => {
    // ResourceCrudPage wraps linked fields (e.g. the translation page's source
    // column) in a control that carries its own onChange. That handler must not
    // shadow Form.Item's store-writing handler: typing has to reach both.
    const onLinkedChange = vi.fn();
    function LinkedFixture() {
      const [form] = Form.useForm();
      return (
        <Form form={form}>
          <ValidatedFormItem label="中文原文" name="source">
            <Input
              id="source"
              onChange={(event) => onLinkedChange(event.target.value)}
            />
          </ValidatedFormItem>
          <Button
            onClick={() => onSaved(form.getFieldValue('source'))}
            type="button"
          >
            保存
          </Button>
        </Form>
      );
    }
    const onSaved = vi.fn();
    render(<LinkedFixture />);

    fireEvent.change(document.getElementById('source')!, {
      target: { value: '控制台' },
    });

    // The linked handler still runs.
    expect(onLinkedChange).toHaveBeenCalledWith('控制台');
    // And antd's store actually received the value (this is what regressed).
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));
    expect(onSaved).toHaveBeenCalledWith('控制台');
  });
});
