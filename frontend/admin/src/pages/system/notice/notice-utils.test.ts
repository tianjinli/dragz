import { describe, expect, it } from 'vitest';
import { isAnnouncementNoticeType, normalizeNoticePriority, normalizeNoticeType } from './notice-utils';

describe('normalizeNoticePriority', () => {
  it('keeps the canonical values', () => {
    expect(normalizeNoticePriority('normal')).toBe('normal');
    expect(normalizeNoticePriority('important')).toBe('important');
    expect(normalizeNoticePriority('urgent')).toBe('urgent');
  });

  it('falls back to normal for anything else, including empty and numbers', () => {
    expect(normalizeNoticePriority(undefined)).toBe('normal');
    expect(normalizeNoticePriority('')).toBe('normal');
    expect(normalizeNoticePriority('high')).toBe('normal');
    expect(normalizeNoticePriority('IMPORTANT')).toBe('normal');
    expect(normalizeNoticePriority(2)).toBe('normal');
    expect(normalizeNoticePriority(null)).toBe('normal');
  });
});

describe('normalizeNoticeType', () => {
  it('accepts notification and defaults everything else to announcement', () => {
    expect(normalizeNoticeType('notification')).toBe('notification');
    expect(normalizeNoticeType('announcement')).toBe('announcement');
    expect(normalizeNoticeType(undefined)).toBe('announcement');
    expect(normalizeNoticeType('')).toBe('announcement');
    expect(normalizeNoticeType('news')).toBe('announcement');
  });
});

describe('isAnnouncementNoticeType', () => {
  it('discriminates announcements from notifications', () => {
    expect(isAnnouncementNoticeType('announcement')).toBe(true);
    expect(isAnnouncementNoticeType('notification')).toBe(false);
    expect(isAnnouncementNoticeType(undefined)).toBe(true);
  });
});
