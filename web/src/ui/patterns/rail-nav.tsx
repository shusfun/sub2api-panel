import type {LucideIcon} from "lucide-react";

export type RailNavItem = {
  id: string;
  label: string;
  href: string;
  icon: LucideIcon;
  visible?: boolean;
  badge?: number;
  active?: boolean;
  onSelect?: () => void;
};

export type RailNavSection = {
  id: string;
  label?: string;
  items: readonly RailNavItem[];
};

export function filterVisibleNavSections(sections: readonly RailNavSection[]): RailNavSection[] {
  return sections
    .map(section => ({
      ...section,
      items: section.items.filter(item => item.visible !== false),
    }))
    .filter(section => section.items.length > 0);
}

/**
 * 分组侧栏导航：支持按开关显隐导航项，并在分组内全部项隐藏时自动省略分组标题。
 */
export function RailNav({
  label,
  sections,
  collapsed = false,
}: {
  label: string;
  sections: readonly RailNavSection[];
  collapsed?: boolean;
}) {
  const visibleSections = filterVisibleNavSections(sections);
  return (
    <nav aria-label={label} className="rail-nav">
      {visibleSections.map(section => (
        <div key={section.id} className="rail-nav-section">
          {section.label && !collapsed && (
            <div className="rail-nav-heading">{section.label}</div>
          )}
          {section.items.map(item => {
            const Icon = item.icon;
            const count = item.badge ?? 0;
            return (
              <a
                key={item.id}
                href={item.href}
                title={collapsed ? item.label : undefined}
                aria-current={item.active ? "page" : undefined}
                onClick={item.onSelect}
              >
                <Icon className="rail-icon" aria-hidden />
                <span className="rail-label">{item.label}</span>
                {count > 0 && (
                  <span className="rail-badge weir-digits" aria-label={`${count} 项待处理`}>{count}</span>
                )}
              </a>
            );
          })}
        </div>
      ))}
    </nav>
  );
}
