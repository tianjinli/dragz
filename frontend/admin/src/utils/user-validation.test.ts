import { describe, expect, it } from 'vitest';
import {
  asciiCredentialError,
  emailError,
  mobileError,
  passwordError,
  stripAsciiCredential,
  usernameError,
} from './user-validation';

describe('user validation', () => {
  it('checks username length before format, one message at a time', () => {
    expect(usernameError('admin1')).toBeUndefined();
    expect(usernameError('user_name')).toBeUndefined();
    expect(usernameError('ab')).toMatch(/4-64/);
    expect(usernameError('1admin')).toMatch(/字母开头|start with a letter/i);
    expect(usernameError('admin-name')).toMatch(/字母|letters/i);
    expect(usernameError('admin.name')).toBeDefined();
    expect(usernameError('管理员')).toBeDefined();
    expect(usernameError('admin 1')).toBeDefined();
    expect(usernameError(`a${'x'.repeat(64)}`)).toMatch(/4-64/);
  });

  it('strips non-ASCII characters from credential input', () => {
    expect(stripAsciiCredential('admin用户')).toBe('admin');
    expect(stripAsciiCredential('P@ssw0rd!')).toBe('P@ssw0rd!');
    expect(asciiCredentialError('admin')).toBeUndefined();
    expect(asciiCredentialError('用户')).toBeDefined();
  });

  it('enforces the password length and character classes', () => {
    expect(passwordError('Aa1!abcd', 8)).toBeUndefined();
    expect(passwordError('abcdefg1', 8)).toBeDefined();
    expect(passwordError('Aa1!abc', 8)).toBeDefined();
    expect(passwordError('Aa1!abcdef', 8)).toBeDefined();
    expect(passwordError('Aa1!111111', 8)).toBeDefined();
    expect(passwordError('Example1!x', 8, 'example')).toBeUndefined();
    expect(passwordError(`Aa1!${'x'.repeat(61)}`, 8)).toBeDefined();
    expect(passwordError('密码Aa1!abcd', 8)).toBeDefined();
  });

  it('accepts optional contact fields and rejects invalid values', () => {
    expect(emailError()).toBeUndefined();
    expect(emailError('admin@example.com')).toBeUndefined();
    expect(emailError('Admin <admin@example.com>')).toBeDefined();
    expect(mobileError()).toBeUndefined();
    expect(mobileError('13800138000')).toBeUndefined();
    expect(mobileError('12800138000')).toBeDefined();
  });
});
