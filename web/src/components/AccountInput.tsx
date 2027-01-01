import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

export type AccountType = 'phone' | 'email';

export function validAccount(type: AccountType, value: string) {
  const account = value.trim();
  return type === 'phone' ? /^(?:1[3-9]\d{9}|\+[1-9]\d{7,14})$/.test(account)
    : account.length <= 254 && /^[^@\s<>;,]+@[^@\s<>;,]+\.[^@\s<>;,]+$/.test(account);
}

export function useAccountInput() {
  const [type, setType] = useState<AccountType>('phone');
  const [account, setAccount] = useState('');
  const [code, setCode] = useState('');
  const [pending, setPending] = useState(false);
  const [confirm, setConfirm] = useState('');
  const [expires, setExpires] = useState<Record<string,number>>({});
  const [now, setNow] = useState(Date.now);
  const wait = Math.max(0,Math.ceil(((expires[type] || 0) - now)/1000));
  useEffect(() => {
    if (!wait) return;
    const timer = window.setTimeout(() => setNow(Date.now()),1000);
    return () => window.clearTimeout(timer);
  }, [wait, now]);
  const reset = (value = '') => {
    setAccount(value);
    setCode('');
    setPending(false);
    setConfirm('');
  };
  const sent = (second = '') => {
    setCode('');
    setPending(true);
    setConfirm(second);
    const time = Date.now();
    setNow(time);
    setExpires(old => ({...old, [type]:time + 60000}));
  };
  return {type, setType, account, code, setCode, reset, wait, pending, confirm, sent,
    valid:validAccount(type,account)};
}

type Props = {
  input: ReturnType<typeof useAccountInput>;
  disabled: boolean;
  sendDisabled?: boolean;
  onSend: () => void;
  onEdit: () => void;
  onTypeChange?: (type:AccountType) => void;
};

export function AccountInput({input, disabled, sendDisabled, onSend, onEdit, onTypeChange}: Props) {
  const {t} = useTranslation();
  const phone = input.type === 'phone';
  const field = 'block w-full min-w-0 rounded-xl border border-gray-300 dark:border-gray-600 bg-transparent px-3 py-2.5 mt-1 text-base focus:ring-2 focus:ring-accent/50';
  return <div className="space-y-3 text-sm">
    <div role="group" aria-label={t('npc.identity')} className="flex gap-2 rounded-xl bg-gray-100 p-1 dark:bg-white/5">
      {(['phone','email'] as const).map(type => <button key={type} type="button" disabled={disabled}
        aria-pressed={input.type === type}
        className={'flex-1 rounded-lg px-2 py-2 text-sm ' + (input.type === type
          ? 'bg-white font-semibold shadow-sm dark:bg-gray-800' : 'text-gray-600 dark:text-gray-400')}
        onClick={() => { if (type !== input.type) { input.setType(type); input.reset(); onTypeChange?.(type); onEdit(); } }}>
        {t(type === 'phone' ? 'npc.phoneLogin' : 'npc.emailLogin')}
      </button>)}
    </div>
    <label className="block">{t(phone ? 'npc.phone' : 'npc.email')}
      <input className={field} type={phone ? 'tel' : 'email'} inputMode={phone ? 'tel' : 'email'}
        autoComplete={phone ? 'tel' : 'email'} autoCapitalize="none" spellCheck={false}
        maxLength={phone ? 16 : 254} placeholder={phone ? t('npc.phoneHint') : 'name@example.com'}
        value={input.account} required disabled={disabled}
        onChange={e => { input.reset(e.target.value); onEdit(); }} />
    </label>
    {input.account && !input.valid && <p className="text-xs text-amber-700 dark:text-amber-300">
      {t(phone ? 'npc.phoneHint' : 'npc.emailHint')}</p>}
    {input.confirm && <p className="text-xs text-amber-700 dark:text-amber-300" role="status">
      {t(input.confirm === 'phone' ? 'npc.confirmPhone' : 'npc.confirmEmail')}</p>}
    <div>
      <label className="block" htmlFor="npc-otp">{t('npc.otp')}</label>
      <div className="flex items-stretch gap-2">
        <input id="npc-otp" className={field} autoComplete="one-time-code" inputMode="numeric"
          placeholder={t('npc.sixDigits')} maxLength={6} required value={input.code}
          onChange={e=>input.setCode(e.target.value.replace(/\D/g,''))} disabled={disabled} />
        <button type="button" className="shrink-0 rounded-xl border px-3 mt-1 disabled:opacity-50"
          disabled={disabled || sendDisabled || input.wait>0 || !input.valid} onClick={onSend}>
          {input.wait ? input.wait+'s' : t('npc.send')}
        </button>
      </div>
      {input.pending && !input.confirm && <p className="mt-2 text-xs text-emerald-700 dark:text-emerald-400" role="status">
        {t(phone ? 'npc.smsSent' : 'npc.emailSent')}</p>}
    </div>
  </div>;
}
