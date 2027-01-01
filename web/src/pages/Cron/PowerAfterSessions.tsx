import { useEffect, useState, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Power } from 'lucide-react';
import api from '@/api/client';
import { Button, Modal } from '@/components/ui';
import { accountCenter } from '@/sso';

type Plan = { phase: string; action: string; delay: number; remaining: number; actions: string[] | null };

export function PowerAfterSessions() {
  const { t } = useTranslation();
  const [plan, setPlan] = useState<Plan>();
  const [choice, setChoice] = useState('');
  const [minutes, setMinutes] = useState(5);
  const [error, setError] = useState(false);
  const [saving, setSaving] = useState(false);
  const [pending, setPending] = useState<{action: string; minutes: number} | null>(null);
  const [writeError, setWriteError] = useState(false);
  const [retry, setRetry] = useState(0);
  const sending = useRef(false);
  const revision = useRef(0);
  const active = !!plan && !['off', 'failed'].includes(plan.phase);
  const options = plan?.actions ?? [];
  const selected = options.includes(choice) ? choice : options[0];
  const center = accountCenter();

  useEffect(() => {
    if (saving) return;
    let timer: number;
    const version = ++revision.current;
    async function refresh() {
      try {
        const data = await api.get<Plan>('/power');
        if (version !== revision.current) return;
        setPlan(data);
        if (data.phase !== 'off' && data.phase !== 'failed') setPending(null);
        setError(false);
      } catch {
        if (version === revision.current) setError(true);
      }
      if (version === revision.current) timer = window.setTimeout(refresh, active ? 5000 : 30000);
    }
    void refresh();
    return () => { ++revision.current; window.clearTimeout(timer); };
  }, [active, saving, retry]);

  async function update(action: string, delay: number) {
    if (sending.current) return;
    sending.current = true;
    ++revision.current;
    setPending(null);
    setWriteError(false);
    setSaving(true);
    try {
      const data = await api.post<Plan>('/power', { action, delay, confirm: true });
      setPlan(data);
      setError(false);
    } catch {
      // The request may have succeeded despite a lost response. Reconcile
      // with a fresh GET and never automatically retry a power operation.
      setWriteError(true);
    } finally {
      sending.current = false;
      setSaving(false);
    }
  }

  const field = 'rounded-lg border border-gray-200 dark:border-gray-700 bg-white dark:bg-gray-900 text-gray-900 dark:text-gray-100 p-2 text-sm';
  return <section className="rounded-xl border border-gray-200 dark:border-gray-800 p-4 space-y-3 text-gray-900 dark:text-gray-100">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 className="flex items-center gap-2 font-medium"><Power size={17} />{t('power.title')}</h3>
      {center && <a href={center} className="text-xs text-emerald-600 dark:text-emerald-400">{t('power.wake')}</a>}
    </div>
    <p className="text-xs leading-relaxed text-gray-500 dark:text-gray-300">{t('power.hint')}</p>
    {plan && <div className="flex flex-wrap gap-2 items-center">
      {active ? <strong>{t('power.' + plan.action)} · {t('power.minutes', { minutes: plan.delay / 60 })}</strong> :
        options.length ? <>
          <select disabled={saving} aria-label={t('power.title')} className={field} value={selected} onChange={e => setChoice(e.target.value)}>
            {options.map(a => <option key={a} value={a}>{t('power.' + a)}</option>)}
          </select>
          <select disabled={saving} className={field} aria-label={t('power.minutes', { minutes })} value={minutes} onChange={e => setMinutes(Number(e.target.value))}>
            {[1, 3, 5, 10, 30, 60].map(m => <option key={m} value={m}>{t('power.minutes', { minutes: m })}</option>)}
          </select>
        </> : <span>{t('power.unsupported')}</span>}
      {(active || options.length > 0) && <Button type="button" loading={saving}
        variant={active ? 'danger' : 'primary'}
        onClick={() => active ? void update('cancel', 0) : setPending({ action: selected, minutes })}
        disabled={plan.phase === 'executing' || (!active && error)}>
        {t(saving ? 'common.saving' : active ? 'power.cancel' : 'power.enable')}
      </Button>}
    </div>}
    {(error || writeError) && <div role="alert" className="text-sm text-amber-600 dark:text-amber-400">
      {t('power.error')} <button type="button" className="underline" onClick={() => {
        setWriteError(false);
        setRetry(value => value + 1);
      }}>{t('common.refresh')}</button>
    </div>}
    <p role="status" className="text-sm text-emerald-700 dark:text-emerald-400">
      {saving ? t('common.saving') : !plan ? (!error && t('common.loading')) :
        !error && t('power.' + plan.phase, { seconds: plan.remaining })}
    </p>
    <Modal open={!!pending} title={t('power.title')} onClose={() => setPending(null)}>
      {pending && <div role="alertdialog" aria-labelledby="power-prompt" onKeyDown={e => {
        if (e.key === 'Escape') setPending(null);
      }}>
        <p id="power-prompt" className="text-gray-900 dark:text-gray-100">
          {t('power.confirm', { action: t('power.' + pending.action), minutes: pending.minutes })}
        </p>
        <p className="mt-2 text-sm text-gray-600 dark:text-gray-300">{t('power.hint')}</p>
        <div className="mt-5 flex flex-wrap justify-end gap-3">
          <Button type="button" autoFocus variant="secondary" onClick={() => setPending(null)}>{t('common.cancel')}</Button>
          <Button type="button" disabled={error || active || !options.includes(pending.action)}
            onClick={() => void update(pending.action, pending.minutes * 60)}>{t('common.confirm')}</Button>
        </div>
      </div>}
    </Modal>
  </section>;
}
