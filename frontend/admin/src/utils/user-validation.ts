import i18n from '@/i18n';

const mobilePattern = /^1[3-9]\d{9}$/;
const emailPattern = /^[^\s@<>()[\],:;\\"]+@[^\s@<>()[\],:;\\"]+\.[^\s@<>()[\],:;\\"]+$/;
const usernameFormatPattern = /^[A-Za-z][A-Za-z0-9_]*$/;
/** Printable ASCII except space — letters, digits, common punctuation (login/signup credentials). */
const asciiCredentialPattern = /^[\x21-\x7E]*$/;

export function stripAsciiCredential(value: string): string {
  return Array.from(value)
    .filter((char) => {
      const code = char.codePointAt(0)!;
      return code >= 0x21 && code <= 0x7e;
    })
    .join('');
}

export function asciiCredentialFromInput(event: { target: { value: string } }): string {
  return stripAsciiCredential(event.target.value);
}

export function asciiCredentialError(value?: string): string | undefined {
  if (!value) return undefined;
  return asciiCredentialPattern.test(value) ? undefined : i18n.t('validation.asciiOnly');
}

export function usernameError(value?: string): string | undefined {
  if (!value) return undefined;
  const length = Array.from(value).length;
  if (length < 4 || length > 64) return i18n.t('validation.usernameLength');
  if (!usernameFormatPattern.test(value)) return i18n.t('validation.usernameFormat');
  return undefined;
}

export function passwordError(value: string, minLength: number, _username?: string): string | undefined {
  if (value && !asciiCredentialPattern.test(value)) return i18n.t('validation.asciiOnly');
  const characterLength = Array.from(value).length;
  if (characterLength < minLength || characterLength > 64) return i18n.t('validation.passwordLength', { min: minLength });
  if (hasSequentialOrRepeatedRun(value, 6)) return i18n.t('validation.passwordSequence');
  const classes = [/[A-Z]/, /[a-z]/, /\d/, /[!-/:-@[-`{-~]/].filter((pattern) => pattern.test(value)).length;
  return classes >= 3 ? undefined : i18n.t('validation.passwordClasses');
}

function hasSequentialOrRepeatedRun(value: string, minimum: number): boolean {
  const chars = Array.from(value.toLowerCase());
  for (let start = 0; start + minimum <= chars.length; start += 1) {
    let ascending = true; let descending = true; let repeated = true;
    for (let index = start + 1; index < start + minimum; index += 1) {
      const previous = chars[index - 1].codePointAt(0)!;
      const current = chars[index].codePointAt(0)!;
      ascending &&= current === previous + 1;
      descending &&= current === previous - 1;
      repeated &&= current === previous;
    }
    if (ascending || descending || repeated) return true;
  }
  return false;
}

export function emailError(value?: string): string | undefined {
  return !value || (value.length <= 255 && emailPattern.test(value)) ? undefined : i18n.t('validation.email');
}

export function mobileError(value?: string): string | undefined {
  return !value || mobilePattern.test(value) ? undefined : i18n.t('validation.mobile');
}

export function formValidator(check: (value?: string) => string | undefined) {
  return (_: unknown, value?: string) => {
    const message = check(value);
    return message ? Promise.reject(new Error(message)) : Promise.resolve();
  };
}
