import { UserRound } from 'lucide-react';
import { avatarInitial } from './UserAvatar';

export function DefaultAvatar({ name }: { name?: string }) {
  const initial = avatarInitial(name);
  return (
    <span aria-hidden className="default-avatar">
      {initial ? (
        <span className="default-avatar-initial">{initial}</span>
      ) : (
        <UserRound size={20} strokeWidth={1.75} />
      )}
    </span>
  );
}
