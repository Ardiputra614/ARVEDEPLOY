import React, { useEffect, useRef, useState } from 'react';
import { apiFetch, setCsrfToken, AuthProviders, DeviceLoginStart, SessionUser } from './api';

const LOGIN_ERRORS: Record<string, string> = {
  denied: 'Login GitHub dibatalkan.',
  invalid_state: 'Sesi login kedaluwarsa atau tidak valid. Coba lagi.',
  not_allowed: 'Akun GitHub ini belum diizinkan masuk ke ARVEDEPLOY.',
  disabled: 'Akun ini dinonaktifkan.',
  not_configured: 'Login GitHub belum dikonfigurasi di server.',
  exchange_failed: 'GitHub menolak kode login. Coba lagi.',
  rate_limited: 'Terlalu banyak percobaan. Tunggu sebentar.',
};

interface Props {
  onLoggedIn: (user: SessionUser) => void | Promise<void>;
  initialError?: string;
}

export default function LoginPage({ onLoggedIn, initialError }: Props) {
  const [providers, setProviders] = useState<AuthProviders | null>(null);
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState(initialError ? LOGIN_ERRORS[initialError] || 'Login gagal.' : '');
  const [device, setDevice] = useState<DeviceLoginStart | null>(null);
  const [showPassword, setShowPassword] = useState(false);
  const pollTimer = useRef<number | undefined>(undefined);

  useEffect(() => {
    apiFetch<AuthProviders>('/api/v1/auth/providers')
      .then(setProviders)
      .catch(() => setProviders({ password: true, github: { web: false, device: false } }));
    return () => window.clearTimeout(pollTimer.current);
  }, []);

  const githubEnabled = providers?.github.web || providers?.github.device;

  async function passwordLogin(e: React.FormEvent) {
    e.preventDefault();
    setError('');
    try {
      const res = await apiFetch<{ user: SessionUser; csrf_token: string }>('/api/v1/auth/login', {
        method: 'POST',
        body: JSON.stringify({ email, password }),
      });
      setCsrfToken(res.csrf_token);
      await onLoggedIn(res.user);
    } catch (err) {
      setError((err as Error).message);
    }
  }

  function poll(loginId: string, intervalSec: number) {
    pollTimer.current = window.setTimeout(async () => {
      try {
        const res = await fetch('/api/v1/auth/github/device/poll', {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ login_id: loginId }),
        });
        const data = await res.json().catch(() => ({}));
        if (res.status === 202) {
          poll(loginId, data.interval || intervalSec);
          return;
        }
        if (!res.ok) {
          setDevice(null);
          setError(data.error || 'Login GitHub gagal.');
          return;
        }
        setCsrfToken(data.csrf_token);
        setDevice(null);
        await onLoggedIn(data.user);
      } catch {
        poll(loginId, intervalSec);
      }
    }, intervalSec * 1000);
  }

  async function startDevice() {
    setError('');
    try {
      const res = await apiFetch<DeviceLoginStart>('/api/v1/auth/github/device', { method: 'POST' });
      setDevice(res);
      poll(res.login_id, res.interval);
    } catch (err) {
      setError((err as Error).message);
    }
  }

  function cancelDevice() {
    window.clearTimeout(pollTimer.current);
    setDevice(null);
  }

  return (
    <div style={{ maxWidth: 400, margin: '10vh auto' }} className="card">
      <h2 style={{ marginTop: 0 }}>Masuk ke ARVEDEPLOY</h2>
      {error && <p style={{ color: 'var(--danger)' }}>{error}</p>}

      {device ? (
        <div style={{ textAlign: 'center' }}>
          <p>Buka halaman ini dan masukkan kode:</p>
          <p>
            <a href={device.verification_uri} target="_blank" rel="noreferrer" style={{ color: 'var(--primary)' }}>
              {device.verification_uri}
            </a>
          </p>
          <div className="device-code">{device.user_code}</div>
          <div className="row" style={{ justifyContent: 'center', marginTop: 12 }}>
            <button className="nav-btn" onClick={() => void navigator.clipboard?.writeText(device.user_code)}>Salin kode</button>
            <button className="nav-btn" onClick={cancelDevice}>Batal</button>
          </div>
          <p style={{ color: 'var(--muted)', fontSize: '0.85rem' }}>Menunggu persetujuan di GitHub…</p>
        </div>
      ) : (
        <>
          {githubEnabled && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10, marginBottom: 16 }}>
              {providers?.github.web && (
                <a className="button github" href="/api/v1/auth/github/login">Masuk dengan GitHub</a>
              )}
              {providers?.github.device && (
                <button className={providers.github.web ? 'nav-btn bordered' : 'button github'} onClick={() => void startDevice()}>
                  Masuk dengan kode perangkat GitHub
                </button>
              )}
            </div>
          )}
          {githubEnabled && !showPassword ? (
            <button className="nav-btn" onClick={() => setShowPassword(true)}>Masuk dengan email &amp; password</button>
          ) : (
            <form onSubmit={passwordLogin} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <input type="email" placeholder="Email" value={email} onChange={(e) => setEmail(e.target.value)} required />
              <input type="password" placeholder="Password" value={password} onChange={(e) => setPassword(e.target.value)} required />
              <button className="primary" type="submit">Masuk</button>
            </form>
          )}
        </>
      )}
    </div>
  );
}
