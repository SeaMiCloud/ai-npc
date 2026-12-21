import { Clock, LayoutDashboard, MessageSquare, Settings } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { NavLink, Outlet, useLocation } from 'react-router-dom';
import { cn } from '@/lib/utils';

const tabs = [
  { key: 'dashboard', path: '/', icon: LayoutDashboard },
  { key: 'chat', path: '/chat', icon: MessageSquare },
  { key: 'cron', path: '/cron', icon: Clock },
  { key: 'settings', path: '/settings', icon: Settings },
];

export default function MobileLayout() {
  const { t } = useTranslation();
  const { pathname } = useLocation();

  return (
    <div className="flex h-screen supports-[height:100dvh]:h-dvh min-w-0 flex-col overflow-hidden bg-gray-50 pt-[env(safe-area-inset-top)] dark:bg-gray-950">
      <main key={pathname} className="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto overscroll-contain p-3">
        <Outlet />
      </main>
      <nav aria-label={t('nav.navigation')} className="grid shrink-0 grid-cols-4 border-t border-gray-200 bg-white pb-[env(safe-area-inset-bottom)] dark:border-white/10 dark:bg-gray-950">
        {tabs.map(({ key, path, icon: Icon }) => (
          <NavLink
            key={key}
            to={path}
            end={path === '/'}
            className={({ isActive }) => cn(
              'flex min-h-[3.5rem] flex-col items-center justify-center gap-1 px-1 py-1 text-xs font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-accent',
              isActive ? 'bg-accent/10 text-accent' : 'text-gray-600 dark:text-gray-300',
            )}
          >
            <Icon size={19} aria-hidden="true" />
            <span>{t(key === 'settings' ? 'projects.settings' : `nav.${key}`)}</span>
          </NavLink>
        ))}
      </nav>
    </div>
  );
}
