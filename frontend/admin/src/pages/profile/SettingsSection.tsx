import type { ReactNode } from 'react';

/**
 * Section frame shared by every profile settings panel: a title, an optional
 * description and the panel body. Deliberately plain — a rule under the header
 * does the separating, so panels never need their own card.
 */
export function SettingsSection({
  children,
  description,
  title,
}: {
  children: ReactNode;
  description?: ReactNode;
  title: ReactNode;
}) {
  return (
    <section className="settings-section">
      <header className="settings-section-header">
        <h2 className="settings-section-title">{title}</h2>
        {description ? <p className="settings-section-desc">{description}</p> : null}
      </header>
      {children}
    </section>
  );
}
