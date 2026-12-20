import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { Page } from './Page';

describe('Page', () => {
  afterEach(cleanup);

  it('wraps children in the page shell', () => {
    const { container } = render(
      <Page>
        <p>内容</p>
      </Page>,
    );

    expect(container.querySelector('.page-shell')).not.toBeNull();
    expect(container.querySelector('p')?.textContent).toBe('内容');
    expect(container.querySelector('.page-heading')).toBeNull();
  });

  it('renders the description and extra in the heading', () => {
    const { container } = render(
      <Page description="页面说明" extra={<button type="button">操作</button>}>
        <p>内容</p>
      </Page>,
    );

    const heading = container.querySelector('.page-heading') as HTMLElement;
    expect(heading.querySelector('.page-description')?.textContent).toBe('页面说明');
    expect(heading.querySelector('button')?.textContent).toBe('操作');
  });

  it('renders extra alone without a description block', () => {
    const { container } = render(
      <Page extra={<span>附加</span>}>
        <p>内容</p>
      </Page>,
    );

    expect(container.querySelector('.page-heading')).not.toBeNull();
    expect(container.querySelector('.page-description')).toBeNull();
  });

  it('renders the description alone', () => {
    const { container } = render(
      <Page description="只有说明">
        <p>内容</p>
      </Page>,
    );

    expect(container.querySelector('.page-description')?.textContent).toBe('只有说明');
  });

  it('skips the heading entirely when neither is given', () => {
    const { container } = render(
      <Page>
        <span>仅内容</span>
      </Page>,
    );

    expect(container.querySelector('.page-heading')).toBeNull();
    expect(container.textContent).toBe('仅内容');
  });
});
