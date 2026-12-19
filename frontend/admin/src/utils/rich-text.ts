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

/**
 * Canonical HTML for equality checks: sanitized, then re-serialized from the
 * parsed DOM with sorted attributes and normalized tag names. Rich text
 * editors (Tiptap) reorder attributes and add link target/rel on links, so a
 * byte comparison would flag a freshly opened document as edited. Link
 * target/rel are editor-managed and ignored here, mirroring the backend
 * sanitizer which only persists href/title on anchors.
 */
const EQUIVALENCE_IGNORED_ATTRS: Record<string, Set<string>> = {
  a: new Set(['rel', 'target']),
};

function canonicalRichText(value: unknown): string {
  const sanitized = sanitizeRichText(value);
  if (!sanitized) return '';
  const template = document.createElement('template');
  template.innerHTML = sanitized;
  const serialize = (node: Node): string => {
    if (node.nodeType === Node.TEXT_NODE) {
      return (node.nodeValue ?? '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;');
    }
    if (!(node instanceof Element)) return '';
    const tag = node.tagName.toLowerCase();
    const ignored = EQUIVALENCE_IGNORED_ATTRS[tag];
    const attrs = Array.from(node.attributes)
      .filter((attr) => !ignored?.has(attr.name))
      .sort((left, right) => left.name.localeCompare(right.name))
      .map(
        (attr) =>
          ` ${attr.name}="${attr.value
            .replace(/&/g, '&amp;')
            .replace(/"/g, '&quot;')}"`,
      )
      .join('');
    const children = Array.from(node.childNodes).map(serialize).join('');
    return `<${tag}${attrs}>${children}</${tag}>`;
  };
  return Array.from(template.content.childNodes).map(serialize).join('');
}

/** Semantic rich-text equality: ignores attribute order and sanitizer noise. */
export function richTextEquals(left: unknown, right: unknown): boolean {
  const normalize = (value: unknown) =>
    hasRichTextContent(value) ? canonicalRichText(value) : '';
  return normalize(left) === normalize(right);
}
