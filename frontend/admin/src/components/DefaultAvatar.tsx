import { UserRound } from 'lucide-react';
import { avatarInitial } from './UserAvatar';

export function DefaultAvatar({ name }: { name?: string }) {
  const initial = avatarInitial(name);
  if (initial) {
    return (
      <span aria-hidden className="default-avatar default-avatar-initial">
        {initial}
      </span>
    );
  }
  return <UserRound aria-hidden className="default-avatar" size={20} strokeWidth={1.75} />;
}
