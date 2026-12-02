import { useState } from 'react';
import { Camera } from 'lucide-react';

/** Round avatar shared by the header trigger and the workbench hero card. */
export function UserAvatar({ size, src }: { size: number; src?: string }) {
  const [failed, setFailed] = useState(false);
  const showImg = Boolean(src) && !failed;
  return (
    <span className="user-avatar" style={{ width: size, height: size }}>
      <span className="user-avatar-face">
        {showImg ? (
          <img alt="" src={src} onError={() => setFailed(true)} />
        ) : (
          <Camera size={Math.round(size * 0.5)} strokeWidth={1.75} />
        )}
      </span>
    </span>
  );
}
