import {useEffect, useState} from 'react';
import {getNpc} from '@/api/npc';
import { LogOut } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { useAuthStore } from '@/store/auth';

export default function MobileSettings({ server = window.location.origin }: { server?: string }) {
  const { t } = useTranslation();
  const logout = useAuthStore((s) => s.logout);
  const [account, setAccount] = useState<boolean>();
  useEffect(() => {
    let active = true;
    getNpc().then(data => { if (active) setAccount(data.account); }).catch(() => {});
    return () => { active = false; };
  }, []);
  const navigate = useNavigate();

  return (
    <section className="mx-auto w-full max-w-md p-2 pt-4 text-gray-900 dark:text-white">
      <h1 className="mb-4 text-xl font-semibold">{t('projects.settings')}</h1>
      <dl className="divide-y divide-gray-200 rounded-2xl border border-gray-200 bg-white dark:divide-white/10 dark:border-white/10 dark:bg-white/5">
        <div className="space-y-1 p-4">
          <dt className="text-sm font-medium">Server</dt>
          <dd className="break-all text-sm text-gray-600 dark:text-gray-300">{server}</dd>
        </div>
        <div className="space-y-1 p-4">
          <dt className="text-sm font-medium">{t('npc.mode')}</dt>
          <dd className="text-gray-600 dark:text-gray-300">{t(account === undefined ? 'npc.unknown' : account ? 'npc.registration' : 'npc.bridge')}</dd>
        </div>
      </dl>
      <button
        type="button"
        className="mt-5 flex min-h-12 w-full items-center justify-center gap-2 rounded-xl border border-red-200 bg-white text-sm font-semibold text-red-700 focus-visible:outline focus-visible:outline-2 dark:border-red-900 dark:bg-red-950/30 dark:text-red-300"
        onClick={() => {
          logout();
          navigate('/login', { replace: true });
        }}
      >
        <LogOut size={17} aria-hidden="true" />
        {t('login.logout')}
      </button>
    </section>
  );
}
