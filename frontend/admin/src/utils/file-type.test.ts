import { describe, expect, it } from 'vitest';
import i18n from '@/i18n';
import { describeFileType, fileTypeLabel } from './file-type';

const zh = i18n.getFixedT('zh-CN');
const en = i18n.getFixedT('en-US');

const row = (fields: Record<string, unknown>) => ({ id: 1, ...fields });

describe('describeFileType', () => {
  it('classifies by extension and exposes an uppercase format', () => {
    expect(describeFileType(row({ extension: 'png', mimeType: 'image/png' }))).toEqual({
      category: 'image',
      format: 'PNG',
    });
    expect(describeFileType(row({ extension: '.xlsx' }))).toEqual({
      category: 'excel',
      format: '',
    });
    expect(describeFileType(row({ originalName: 'archive.tar.gz' }))).toEqual({
      category: 'archive',
      format: 'GZ',
    });
  });

  it('falls back to the mime type when the extension is missing', () => {
    expect(describeFileType(row({ mimeType: 'image/jpeg' }))).toEqual({
      category: 'image',
      format: 'JPG',
    });
    expect(describeFileType(row({ mimeType: 'application/pdf' }))).toEqual({
      category: 'pdf',
      format: '',
    });
    expect(describeFileType(row({ mimeType: 'text/plain' }))).toEqual({
      category: 'text',
      format: 'TXT',
    });
  });

  it('keeps unknown extensions as a generic file type', () => {
    expect(
      describeFileType(row({ extension: 'dwg', mimeType: 'application/octet-stream' })),
    ).toEqual({ category: 'file', format: 'DWG' });
    expect(describeFileType(row({ mimeType: 'application/octet-stream' }))).toEqual({
      category: 'unknown',
      format: '',
    });
    expect(describeFileType(row({}))).toEqual({ category: 'unknown', format: '' });
  });
});

describe('fileTypeLabel', () => {
  it('translates common file types into readable Chinese labels', () => {
    expect(fileTypeLabel(row({ extension: 'png', mimeType: 'image/png' }), zh)).toBe('PNG 图片');
    expect(fileTypeLabel(row({ extension: 'docx', mimeType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' }), zh)).toBe('Word 文档');
    expect(fileTypeLabel(row({ extension: 'xlsx' }), zh)).toBe('Excel 表格');
    expect(fileTypeLabel(row({ extension: 'pdf', mimeType: 'application/pdf' }), zh)).toBe('PDF 文档');
    expect(fileTypeLabel(row({ extension: 'pptx' }), zh)).toBe('PPT 演示文稿');
    expect(fileTypeLabel(row({ extension: 'csv' }), zh)).toBe('CSV 表格');
    expect(fileTypeLabel(row({ extension: 'zip' }), zh)).toBe('ZIP 压缩包');
    expect(fileTypeLabel(row({ extension: 'mp4' }), zh)).toBe('MP4 视频');
    expect(fileTypeLabel(row({ extension: 'mp3' }), zh)).toBe('MP3 音频');
    expect(fileTypeLabel(row({ extension: 'txt' }), zh)).toBe('TXT 文本');
    expect(fileTypeLabel(row({ extension: 'ts' }), zh)).toBe('TS 代码');
    expect(fileTypeLabel(row({ extension: 'dwg' }), zh)).toBe('DWG 文件');
    expect(fileTypeLabel(row({}), zh)).toBe('未知类型');
  });

  it('translates labels for English users', () => {
    expect(fileTypeLabel(row({ extension: 'png' }), en)).toBe('PNG image');
    expect(fileTypeLabel(row({ extension: 'docx' }), en)).toBe('Word document');
    expect(fileTypeLabel(row({ extension: 'zip' }), en)).toBe('ZIP archive');
    expect(fileTypeLabel(row({}), en)).toBe('Unknown type');
  });
});
