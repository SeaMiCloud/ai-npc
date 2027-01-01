import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowDown, ArrowUp } from 'lucide-react';
import { Card } from '@/components/ui';
import { getNpc } from '@/api/npc';

function bytes(value: number) {
  const units = ['B','KB','MB','GB','TB'];
  let i = 0;
  while (value >= 1024 && i < units.length-1) { value /= 1024; i++; }
  return value.toFixed(i && value < 100 ? 1 : 0) + ' ' + units[i];
}

type Sample = { rx: number; tx: number; time: number };

export default function TrafficCard() {
  const { t } = useTranslation();
  const [sample, setSample] = useState<(Sample & {speed?: number})>();
  useEffect(() => {
    let previous: Sample | undefined;
    let active = true, pending = false;
    async function refresh() {
      if (document.hidden) { previous = undefined; return; }
      if (pending) return;
      pending = true;
      try {
        const data = await getNpc();
        if (!active) return;
        const rx = data.received_bytes, tx = data.sent_bytes, time = performance.now();
        if (!Number.isFinite(rx) || !Number.isFinite(tx)) return;
        const speed = previous && time > previous.time && rx >= previous.rx && tx >= previous.tx
          ? (rx - previous.rx + tx - previous.tx) * 1000 / (time - previous.time) : undefined;
        previous = {rx,tx,time};
        setSample({...previous, speed});
      } catch {
        previous = undefined;
        if (active) setSample(undefined);
      } finally { pending = false; }
    }
    void refresh();
    const timer = window.setInterval(refresh, 2000);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      active = false;
      clearInterval(timer);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, []);
  return <Card className="min-w-0 !p-4">
    <div title={t('npc.since')} className="space-y-1 text-xs tabular-nums text-gray-500 dark:text-gray-400">
      <p className="font-medium">{t('npc.traffic')}</p>
      <div className="flex flex-wrap justify-between items-center gap-1">
        <span className="flex items-center"><ArrowDown size={13} className="text-emerald-500"/>{t('npc.received')}</span>
        <strong className="text-gray-900 dark:text-white">{sample ? bytes(sample.rx) : '—'}</strong>
      </div>
      <div className="flex flex-wrap justify-between items-center gap-1">
        <span className="flex items-center"><ArrowUp size={13} className="text-blue-500"/>{t('npc.sent')}</span>
        <strong className="text-gray-900 dark:text-white">{sample ? bytes(sample.tx) : '—'}</strong>
      </div>
      <div className="flex flex-wrap justify-between gap-1 border-t border-gray-200 dark:border-white/10 pt-1">
        <span>{t('npc.speed')}</span>
        <strong className="text-emerald-700 dark:text-accent">{sample?.speed != null ? bytes(sample.speed)+'/s' : '—'}</strong>
      </div>
    </div>
  </Card>;
}
