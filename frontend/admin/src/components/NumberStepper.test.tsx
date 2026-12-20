import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { NumberStepper } from './NumberStepper';

function parts(container: HTMLElement) {
  const [minus, plus] = Array.from(container.querySelectorAll('button')) as HTMLButtonElement[];
  const input = container.querySelector('input') as HTMLInputElement;
  return { minus, plus, input };
}

describe('NumberStepper', () => {
  afterEach(cleanup);

  it('renders the value, label, suffix and step on the input', () => {
    const { container } = render(<NumberStepper label="小时" max={720} min={1} step={2} suffix="小时" value={72} />);

    const { input } = parts(container);
    expect(input.value).toBe('72');
    expect(input.min).toBe('1');
    expect(input.max).toBe('720');
    expect(input.step).toBe('2');
    expect(input.getAttribute('aria-label')).toBe('小时');
    expect(screen.getByText('小时')).toBeTruthy();
    expect(screen.getByLabelText('小时 -')).toBeTruthy();
    expect(screen.getByLabelText('小时 +')).toBeTruthy();
  });

  it('steps by one via the buttons and commits the result', () => {
    const onChange = vi.fn();
    const onCommit = vi.fn();
    const { container } = render(<NumberStepper max={10} min={0} onChange={onChange} onCommit={onCommit} value={5} />);
    const { minus, plus } = parts(container);

    fireEvent.click(plus);
    expect(onChange).toHaveBeenCalledWith(6);
    expect(onCommit).toHaveBeenCalledWith(6);

    onChange.mockClear();
    onCommit.mockClear();
    fireEvent.click(minus);
    expect(onChange).toHaveBeenCalledWith(4);
    expect(onCommit).toHaveBeenCalledWith(4);
  });

  it('disables the buttons at the min/max bounds', () => {
    const { container } = render(<NumberStepper max={2} min={0} value={0} />);
    const { minus, plus } = parts(container);

    expect(minus.disabled).toBe(true);
    expect(plus.disabled).toBe(false);
  });

  it('clamps typed input through onChange without committing', () => {
    const onChange = vi.fn();
    const onCommit = vi.fn();
    const { container } = render(<NumberStepper max={10} min={1} onChange={onChange} onCommit={onCommit} value={5} />);
    const { input } = parts(container);

    fireEvent.change(input, { target: { value: '99' } });
    expect(onChange).toHaveBeenCalledWith(10);
    expect(onCommit).not.toHaveBeenCalled();
  });

  it('falls back to the min (or 0) for non-numeric input', () => {
    const onChange = vi.fn();
    const { container } = render(<NumberStepper min={3} onChange={onChange} value={5} />);
    const { input } = parts(container);

    fireEvent.change(input, { target: { value: 'abc' } });
    expect(onChange).toHaveBeenCalledWith(3);
  });

  it('disables everything while disabled', () => {
    const { container } = render(<NumberStepper disabled value={5} />);
    const { minus, plus, input } = parts(container);

    expect(minus.disabled).toBe(true);
    expect(plus.disabled).toBe(true);
    expect(input.disabled).toBe(true);
  });

  it('omits aria-labels when no label is provided', () => {
    const { container } = render(<NumberStepper value={5} />);
    const { minus, plus, input } = parts(container);

    expect(minus.getAttribute('aria-label')).toBeNull();
    expect(plus.getAttribute('aria-label')).toBeNull();
    expect(input.getAttribute('aria-label')).toBeNull();
  });
});
