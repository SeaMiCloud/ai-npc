import { useId, useState } from 'react';
import { Brain, Loader2, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { getExternalModelOptions, setExternalModel, type ExternalModelChoice, type ExternalModelOptions } from '@/api/sessions';

const followSession: ExternalModelChoice = { model: '', effort: '' };

export default function SharedModelPicker({ project, thread }: { project: string; thread: string }) {
  const { t } = useTranslation();
  const modelID = useId();
  const effortID = useId();
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState(false);
  const [options, setOptions] = useState<ExternalModelOptions>();
  const [draft, setDraft] = useState(followSession);
  const current = options?.models.find(model => model.model === options.choice.model);
  const selected = options?.models.find(model => model.model === draft.model);
  const effortLabel = (effort: string) => t(`mobileChat.effort.${effort}`, { defaultValue: effort });

  const show = async () => {
    setOpen(true);
    setError(false);
    setLoading(true);
    setOptions(undefined);
    try {
      const result = await getExternalModelOptions(project, thread);
      setOptions(result);
      const match = result.models.find(model => model.model === result.choice.model);
      setDraft(match ? { model: match.model, effort: match.efforts.includes(result.choice.effort) ? result.choice.effort : '' } : followSession);
    } catch {
      setError(true);
    } finally {
      setLoading(false);
    }
  };

  const save = async () => {
    setSaving(true);
    setError(false);
    try {
      const choice = await setExternalModel(project, thread, draft);
      setOptions(previous => previous && { ...previous, choice });
      setOpen(false);
    } catch {
      setError(true);
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <button type="button" onClick={() => void show()} aria-label={t('cmd.model')} aria-haspopup="dialog" className="flex min-h-8 max-w-full items-center gap-1 rounded-full bg-gray-100 px-2.5 text-xs text-gray-700 dark:bg-gray-800 dark:text-gray-200">
        <Brain size={14} className="shrink-0" />
        <span className="truncate">{current ? (current.name || current.model) : t('cmd.model')}</span>
        {current && options?.choice.effort && <span className="shrink-0">· {effortLabel(options.choice.effort)}</span>}
      </button>
      {open && <div className="fixed inset-0 z-[80] flex items-end justify-center bg-black/40" onClick={() => { if (!loading && !saving) setOpen(false); }}>
        <section role="dialog" aria-modal="true" aria-labelledby="mobile-model-title" onClick={event => event.stopPropagation()}
          className="max-h-[85dvh] w-full max-w-lg space-y-3 overflow-y-auto rounded-t-2xl bg-white p-4 pb-[max(1rem,env(safe-area-inset-bottom))] text-gray-900 dark:bg-gray-950 dark:text-white">
          <div className="flex items-center justify-between">
            <h2 id="mobile-model-title" className="text-base font-semibold">{t('cmd.model')}</h2>
            <button type="button" className="grid h-10 w-10 place-items-center rounded-lg" disabled={loading || saving} aria-label={t('common.close')} onClick={() => setOpen(false)}><X size={18} /></button>
          </div>
          <p className="text-xs text-gray-500">{t('mobileChat.nextTurn')}</p>
          {loading && <Loader2 className="animate-spin text-accent" size={18} role="status" aria-label={t('common.loading')} />}
          {error && <p role="alert" className="text-sm text-red-600">{t('chat.sessionActionFailed', { defaultValue: 'Unable to update the session' })}</p>}
          {!loading && options && <>
            <div className="space-y-1 text-sm">
              <label htmlFor={modelID}>{t('cmd.model')}</label>
              <select id={modelID} className="block h-11 w-full rounded-lg border border-gray-300 bg-white px-2 text-base dark:border-gray-800 dark:bg-gray-900" value={draft.model} disabled={saving} onChange={event => {
                const next = options.models.find(model => model.model === event.target.value);
                const defaultEffort = next?.default_effort ?? '';
                setDraft(next ? { model: next.model, effort: next.efforts.includes(defaultEffort) ? defaultEffort : '' } : followSession);
              }}>
                <option value="">{t('mobileChat.followSession')}</option>
                {options.models.map(model => <option key={model.model} value={model.model}>{model.name || model.model}</option>)}
              </select>
            </div>
            {selected && selected.efforts.length > 0 && <div className="space-y-1 text-sm">
              <label htmlFor={effortID}>{t('cmd.reasoning')}</label>
              <select id={effortID} className="block h-11 w-full rounded-lg border border-gray-300 bg-white px-2 text-base dark:border-gray-800 dark:bg-gray-900" value={draft.effort} disabled={saving} onChange={event => setDraft({ ...draft, effort: event.target.value })}>
                <option value="">{t('settings.default')}</option>
                {selected.efforts.map(effort => <option value={effort} key={effort}>{effortLabel(effort)}</option>)}
              </select>
            </div>}
            <button type="button" className="min-h-11 w-full rounded-xl bg-accent text-sm font-semibold text-black disabled:opacity-50" disabled={saving} onClick={() => void save()}>{t(saving ? 'common.saving' : 'common.save')}</button>
          </>}
        </section>
      </div>}
    </>
  );
}
