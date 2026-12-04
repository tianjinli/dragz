import { Input } from 'antd';
import { Grid3X3, X } from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { getLucideIconList, iconNode } from '@/router/menu-utils';
import { paginationPageWindow } from '@/utils/pagination';

const PAGE_SIZE = 30;

export interface IconPickerProps {
  'aria-label'?: string;
  disabled?: boolean;
  id?: string;
  onChange?: (value: string | undefined) => void;
  value?: string;
}

function iconName(value?: string) {
  return (value || '').replace(/^lucide:/, '');
}

export function IconPicker({ disabled, id, onChange, value }: IconPickerProps) {
  const { t } = useTranslation();
  const rootRef = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const list = useMemo(() => {
    const needle = keyword.trim().toLowerCase();
    if (!needle) return getLucideIconList();
    return getLucideIconList().filter((item) => item.search.includes(needle));
  }, [keyword]);
  const totalPages = Math.max(1, Math.ceil(list.length / PAGE_SIZE));
  const currentPage = Math.min(page, totalPages);
  const pageItems = list.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE);
  const pageWindow = paginationPageWindow(currentPage, totalPages);
  useEffect(() => { setPage(1); }, [keyword]);
  useEffect(() => { if (disabled) setOpen(false); }, [disabled]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: Event) => {
      const target = event.target;
      if (!(target instanceof Node)) return;
      if (rootRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    const timer = window.setTimeout(() => {
      document.addEventListener('mousedown', onPointerDown);
      document.addEventListener('touchstart', onPointerDown);
      document.addEventListener('keydown', onKeyDown);
    }, 0);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('touchstart', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

  const select = (next: string | undefined) => {
    onChange?.(next);
    setOpen(false);
  };
  const changePage = (next: number) => setPage(Math.min(Math.max(next, 1), totalPages));

  return (
    <div className={`icon-picker${disabled ? ' is-disabled' : ''}`} ref={rootRef}>
      <div
        className="icon-picker-box"
        id={id}
        onClick={(event) => {
          event.preventDefault();
          event.stopPropagation();
          if (disabled) return;
          setOpen((wasOpen) => !wasOpen);
        }}
        onKeyDown={(event) => {
          if (disabled) return;
          if (event.key === 'Escape') { setOpen(false); return; }
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            setOpen((wasOpen) => !wasOpen);
          }
        }}
      >
        <span className="icon-picker-name">{value ? iconName(value) : <span className="icon-picker-placeholder">{t('common.select')}</span>}</span>
        {value ? <span className="icon-picker-clear" role="button" tabIndex={-1} onClick={(event) => { event.stopPropagation(); select(undefined); }}><X size={14} /></span> : null}
        <button
          aria-expanded={open}
          aria-haspopup="dialog"
          aria-label={t('common.selectIcon')}
          className="icon-picker-icon"
          disabled={disabled}
          type="button"
          tabIndex={-1}
          onKeyDown={(event) => event.stopPropagation()}
        >
          {value ? iconNode(value) : <span className="icon-picker-grid-button"><Grid3X3 size={16} /></span>}
        </button>
      </div>
      {open ? (
        <div className="icon-picker-popover" role="dialog" aria-label={t('common.selectIcon')}>
          <Input allowClear placeholder={t('common.searchIcon')} value={keyword} onChange={(event) => setKeyword(event.target.value)} />
          <div className="icon-picker-grid">
            {pageItems.map((item) => (
              <button
                key={item.value}
                aria-label={iconName(item.value)}
                className={`icon-picker-item${value === item.value ? ' is-active' : ''}`}
                onClick={() => select(item.value)}
                title={iconName(item.value)}
                type="button"
              >
                <item.Component size={18} />
                <span className="icon-picker-item-name">{iconName(item.value)}</span>
              </button>
            ))}
          </div>
          <div className="icon-picker-pagination">
            <div className="icon-picker-pagination-pages">
              <button aria-label={t('common.firstPage')} disabled={currentPage <= 1} type="button" onClick={() => changePage(1)}>|&lt;</button>
              <button aria-label={t('common.prev5')} disabled={currentPage <= 1} type="button" onClick={() => changePage(currentPage - 5)}>&lt;&lt;</button>
              {pageWindow.map((pageNumber) => <button aria-current={pageNumber === currentPage ? 'page' : undefined} className={pageNumber === currentPage ? 'active' : undefined} key={pageNumber} type="button" onClick={() => changePage(pageNumber)}>{pageNumber}</button>)}
              <button aria-label={t('common.next5')} disabled={currentPage >= totalPages} type="button" onClick={() => changePage(currentPage + 5)}>&gt;&gt;</button>
              <button aria-label={t('common.lastPage')} disabled={currentPage >= totalPages} type="button" onClick={() => changePage(totalPages)}>&gt;|</button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
