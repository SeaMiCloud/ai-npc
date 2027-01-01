import {isLocalSession} from '@/api/client';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Copy, Eye, EyeOff } from 'lucide-react';
import { Button, Card, Input } from '@/components/ui';
import { useAuthStore } from '@/store/auth';

export default function AccessDetails() {
  const { t } = useTranslation();
  const token = useAuthStore(state => state.token);
  const [shown, setShown] = useState(false);
  const [copyResult, setCopyResult] = useState('');

  if (token.startsWith('npc-session-') || isLocalSession(token)) return null;
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(token);
      setCopyResult(t('access.copied'));
    } catch {
      setCopyResult(t('access.copyFailed'));
    }
  };

  return (
    <Card className="space-y-3">
      <h2 className="text-sm font-semibold text-gray-900 dark:text-white">{t('access.title')}</h2>
      <Input label={t('access.address')} aria-label={t('access.address')} value={window.location.origin} readOnly />
      {token && <>
        <Input label={t('access.token')} aria-label={t('access.token')} autoComplete="off" value={shown ? token : '••••••••••••••••'} readOnly />
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="secondary" size="sm" type="button" aria-pressed={shown} onClick={() => setShown(value => !value)}>
            {shown ? <EyeOff size={14} /> : <Eye size={14} />}{t(shown ? 'access.hide' : 'access.show')}
          </Button>
          <Button variant="secondary" size="sm" type="button" onClick={() => void copy()}><Copy size={14} />{t('access.copy')}</Button>
          {copyResult && <span role="status" className="text-xs text-gray-600 dark:text-gray-300">{copyResult}</span>}
        </div>
      </>}
    </Card>
  );
}
