import { act, cleanup, render, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

type CapturedProps = {
  dataSource: Array<Record<string, unknown>>;
  rowClassName: (row: Record<string, unknown>) => string;
  rowSelection?: {
    selectedRowKeys: number[];
    onChange: (keys: number[]) => void;
    getCheckboxProps: (row: Record<string, unknown>) => Record<string, unknown>;
  };
};

// The real TablePanel renders an antd Table; capturing its props keeps this
// test about the disabled-row wiring instead of about table markup.
const captured = vi.hoisted(() => ({ props: null as CapturedProps | null }));

vi.mock('./TablePanel', () => ({
  TablePanel: (props: CapturedProps) => {
    captured.props = props;
    return null;
  },
}));

import { DataTablePage } from './DataTablePage';

const rows = [
  { id: 1, name: '启用项', enabled: true },
  { id: 2, name: '停用项', enabled: false },
];

function renderPage() {
  return render(
    <DataTablePage
      title="用户"
      columns={[{ title: '名称', dataIndex: 'name' }]}
      loadData={() => Promise.resolve(rows)}
      selectable
    />,
  );
}

async function ready() {
  await waitFor(() => expect(captured.props?.dataSource).toHaveLength(2));
  return captured.props!;
}

describe('DataTablePage disabled rows', () => {
  afterEach(() => {
    cleanup();
    captured.props = null;
  });

  it('de-emphasises a disabled row and blocks its checkbox', async () => {
    renderPage();
    const props = await ready();

    expect(props.rowClassName(rows[0])).toBe('');
    expect(props.rowClassName(rows[1])).toBe('list-row-disabled');

    expect(props.rowSelection!.getCheckboxProps(rows[0])).toEqual({});
    expect(props.rowSelection!.getCheckboxProps(rows[1])).toMatchObject({
      disabled: true,
      style: { pointerEvents: 'none' },
    });
    expect(String(props.rowSelection!.getCheckboxProps(rows[1]).title)).toContain('已停用');
  });

  it('drops a disabled key that reaches the selection', async () => {
    renderPage();
    const props = await ready();

    act(() => props.rowSelection!.onChange([1, 2]));

    await waitFor(() => expect(captured.props!.rowSelection!.selectedRowKeys).toEqual([1]));
  });
});
