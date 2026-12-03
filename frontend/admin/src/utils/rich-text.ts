import DOMPurify from 'dompurify';

const BLOCK_TAGS = new Set([
  'ADDRESS',
  'BLOCKQUOTE',
  'DIV',
  'H1',
  'H2',
  'H3',
  'H4',
  'H5',
  'H6',
  'LI',
  'OL',
  'P',
  'PRE',
  'UL',
]);

DOMPurify.addHook('afterSanitizeAttributes', (node) => {
  if (!(node instanceof Element)) return;
  if (node.tagName === 'A') {
    node.setAttribute('rel', 'noopener noreferrer');
    if (node.getAttribute('target') === '_blank') node.setAttribute('target', '_blank');
  }
});

export function sanitizeRichText(value: unknown): string {
  return DOMPurify.sanitize(String(value ?? ''), {
    ALLOWED_TAGS: [
      'a',
      'b',
      'blockquote',
      'br',
      'code',
      'div',
      'em',
      'h1',
      'h2',
      'h3',
      'h4',
      'hr',
      'i',
      'li',
      'ol',
      'p',
      'pre',
      's',
      'strike',
      'strong',
      'u',
      'ul',
    ],
    ALLOWED_ATTR: ['alt', 'class', 'href', 'rel', 'start', 'target', 'title'],
    ALLOW_DATA_ATTR: false,
  });
}

export function richTextToPlainText(value: unknown): string {
  const document = new DOMParser().parseFromString(sanitizeRichText(value), 'text/html');
  let text = '';
  const append = (node: Node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      text += node.nodeValue || '';
      return;
    }
    if (!(node instanceof Element)) return;
    if (node.tagName === 'BR') {
      text += '\n';
      return;
    }
    node.childNodes.forEach(append);
    if (BLOCK_TAGS.has(node.tagName) && !text.endsWith('\n')) text += '\n';
  };
  document.body.childNodes.forEach(append);
  return text
    .replace(/\u00a0/g, ' ')
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

export function hasRichTextContent(value: unknown): boolean {
  return richTextToPlainText(value).length > 0;
}
