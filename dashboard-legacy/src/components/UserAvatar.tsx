import { useEffect, useState } from 'react';

interface UserAvatarProps {
  photoUrl?: string;
  name?: string;
  className?: string;
}

/** Foto de perfil do Telegram com fallback limpo para a inicial do
 * nome quando não há photo_url ou ela expirou (onError). */
export function UserAvatar({ photoUrl, name, className }: UserAvatarProps) {
  const [failed, setFailed] = useState(false);
  useEffect(() => setFailed(false), [photoUrl]);
  const initial = Array.from((name || '?').trim())[0]?.toLocaleUpperCase('pt-BR') || '?';
  if (!photoUrl || failed) return <>{initial}</>;
  return (
    <img
      src={photoUrl}
      alt=""
      className={className || 'w-full h-full object-cover'}
      onError={() => setFailed(true)}
    />
  );
}

/** Nome completo a partir de first/last name do Telegram. */
export function fullName(first?: string, last?: string): string {
  return [first, last].filter(Boolean).join(' ').trim();
}
