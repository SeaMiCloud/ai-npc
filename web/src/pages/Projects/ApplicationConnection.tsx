import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge, Button, Card, Input } from '@/components/ui';
import { getApplication, runApplication, type ApplicationStatus } from '@/api/projects';

export default function ApplicationConnection({ project, cli = false }: { project: string; cli?: boolean }) {
  const { t } = useTranslation();
  const [endpoint, setEndpoint] = useState('');
  const [autoStart, setAutoStart] = useState(true);
  const [status, setStatus] = useState<ApplicationStatus>();
  const [action, setAction] = useState<'check' | 'start' | 'save'>();
  const [error, setError] = useState('');

  useEffect(() => {
    let current = true;
    getApplication(project).then(result => {
      if (!current) return;
      setEndpoint(result.saved_endpoint ?? '');
      setAutoStart(result.auto_start ?? true);
      setStatus(result);
    }).catch((failure: Error) => {
      if (current) setError(failure.message);
    });
    return () => { current = false; };
  }, [project]);

  const run = async (next: 'check' | 'start' | 'save') => {
    setAction(next);
    setError('');
    try {
      const result = await runApplication(project, next, endpoint.trim(), next === 'save' ? autoStart : undefined);
      setStatus(result);
      setEndpoint(result.endpoint ?? '');
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      setAction(undefined);
    }
  };

  if (cli) {
    return (
      <Card className="space-y-3">
        <h3 className="text-sm font-semibold">{t('appRuntime.cliTitle', 'Command-line application')}</h3>
        <p className="text-sm text-gray-500">{t('appRuntime.cliHint', 'AI-NPC launches the configured CLI when a session needs it.')}</p>
        {status && (
          <div className="flex flex-wrap gap-2">
            <Badge variant={status.installed ? 'success' : 'default'}>{t(status.installed ? 'appRuntime.installed' : 'appRuntime.missing')}</Badge>
            {status.checked && <Badge variant={status.connected ? 'success' : 'danger'}>{status.connected ? status.cli_version || t('appRuntime.cliReady', 'CLI ready') : t('appRuntime.cliFailed', 'CLI launch failed')}</Badge>}
          </div>
        )}
        {status?.executable && <p className="break-all text-xs text-gray-500">{status.executable}</p>}
        <Button variant="secondary" disabled={!!action || !status?.installed} loading={action === 'check'} onClick={() => void run('check')}>
          {t('appRuntime.cliCheck', 'Check CLI')}
        </Button>
        {error && <p role="alert" className="text-sm text-red-600">{error}</p>}
      </Card>
    );
  }

  const checked = status?.endpoint === endpoint.trim();
  return (
    <Card className="space-y-3">
      <h3 className="text-sm font-semibold">{t('appRuntime.title')}</h3>
      {status && (
        <div className="flex flex-wrap gap-2">
          <Badge variant={status.installed ? 'success' : 'default'}>{t(status.installed ? 'appRuntime.installed' : 'appRuntime.missing')}</Badge>
          {checked && <Badge variant={status.connected ? 'success' : 'default'}>{t(status.connected ? 'appRuntime.serverOnline' : 'appRuntime.serverOffline')}</Badge>}
          {checked && <Badge variant={status.desktop_connected ? 'success' : 'default'}>
            {t(status.desktop_connected ? 'appRuntime.desktopOnline' : status.desktop_running ? 'appRuntime.desktopWaiting' : 'appRuntime.desktopStopped')}
          </Badge>}
        </div>
      )}
      {status?.executable && <p className="break-all text-xs text-gray-500">{status.executable}</p>}
      <Input label={t('appRuntime.endpoint')} placeholder="ws://127.0.0.1:27691" value={endpoint}
        onChange={event => setEndpoint(event.target.value)} disabled={!!action} />
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={autoStart} disabled={!!action} onChange={event => setAutoStart(event.target.checked)} />
        {t('appRuntime.autoStart')}
      </label>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" disabled={!!action || !endpoint.trim()} loading={action === 'check'} onClick={() => void run('check')}>{t('appRuntime.check')}</Button>
        <Button variant="secondary" disabled={!!action || !endpoint.trim()} loading={action === 'start'} onClick={() => void run('start')}>{t('appRuntime.start')}</Button>
        <Button disabled={!!action || !endpoint.trim() || (endpoint.trim() === status?.saved_endpoint && autoStart === status?.auto_start)} loading={action === 'save'} onClick={() => void run('save')}>{t('appRuntime.saveSettings')}</Button>
      </div>
      {status?.restart_required && <p role="status" className="text-xs text-amber-700 dark:text-amber-300">{t('appRuntime.restart')}</p>}
      {error && <p role="alert" className="text-sm text-red-600">{error}</p>}
    </Card>
  );
}
