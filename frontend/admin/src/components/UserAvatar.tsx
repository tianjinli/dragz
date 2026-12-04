import { useState } from 'react';
import { UserRound } from 'lucide-react';

/** First visible character of a name: CJK names keep the character, latin names uppercase the letter. */
export function avatarInitial(name?: string) {
  const value = (name ?? '').trim();
  if (!value) return '';
  const first = Array.from(value)[0] ?? '';
  return /[a-z]/i.test(first) ? first.toUpperCase() : first;
}

/** Round avatar shared by the header trigger, the workbench hero card and list rows. */
export function UserAvatar({
  name,
  size,
  src,
}: {
  name?: string;
  size: number;
  src?: string;
}) {
  const [failed, setFailed] = useState(false);
  const showImg = Boolean(src) && !failed;
  const initial = avatarInitial(name);
  return (
    <span className="user-avatar" style={{ width: size, height: size }}>
      <span className="user-avatar-face">
        {showImg ? (
          <img alt="" src={src} onError={() => setFailed(true)} />
        ) : initial ? (
          <span
            className="user-avatar-initial"
            style={{ fontSize: Math.round(size * 0.42) }}
          >
            {initial}
          </span>
        ) : (
          <UserRound size={Math.round(size * 0.5)} strokeWidth={1.75} />
        )}
      </span>
    </span>
  );
}

/**
 * Table-cell avatar. The flex wrapper keeps the 28px avatar vertically centred
 * in the row instead of sitting on the text baseline. With `onClick` it becomes
 * a zoom-in trigger for the fullscreen preview.
 */
export function UserAvatarCell({
  label,
  name,
  onClick,
  src,
}: {
  label?: string;
  name?: string;
  onClick?: () => void;
  src?: string;
}) {
  const avatar = <UserAvatar name={name} size={28} src={src} />;
  return (
    <span className="user-avatar-cell">
      {onClick ? (
        <button
          aria-label={label}
          className="user-avatar-preview"
          type="button"
          onClick={onClick}
        >
          {avatar}
        </button>
      ) : (
        avatar
      )}
    </span>
  );
}
