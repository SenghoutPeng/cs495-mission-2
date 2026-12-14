import React, { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Lock, Mail } from 'lucide-react';
import { toast } from 'sonner';
import { OneDriveLogo } from '../components/Header';
import { useAuth } from '../context/AuthContext';

export function LoginPage() {
  const { login } = useAuth();
  const navigate = useNavigate();
  const [identifier, setIdentifier] = useState('');
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await login(identifier, password);
      toast.success('Signed in to VaultSync');
      navigate('/dashboard', { replace: true });
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Invalid credentials';
      setError(msg);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center bg-[#F5F5F5] px-4 text-[#242424]">
      <div className="w-full max-w-md rounded-xl border border-[#E1DFDD] bg-white p-8 shadow-lg">
        <div className="flex flex-col items-center text-center">
          <OneDriveLogo />
          <h1 className="mt-4 text-xl font-semibold tracking-tight text-[#242424]">
            Sign in to VaultSync OneDrive
          </h1>
          <p className="mt-1 text-xs text-[#616161]">
            Distributed File Storage & Synchronization Platform
          </p>
        </div>

        <form onSubmit={(e) => void handleSubmit(e)} className="mt-7 space-y-4">
          {error && (
            <div className="rounded-md border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-xs text-rose-700">
              {error}
            </div>
          )}

          <div>
            <label className="block text-xs font-medium text-[#424242]" htmlFor="identifier">
              Email or Username
            </label>
            <div className="relative mt-1.5">
              <Mail className="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-[#707070]" />
              <input
                id="identifier"
                type="text"
                required
                autoComplete="username"
                value={identifier}
                onChange={(e) => setIdentifier(e.target.value)}
                placeholder="admin@example.com"
                className="w-full rounded-md border border-[#C8C6C4] bg-white py-2 pl-9 pr-3.5 text-sm text-[#242424] placeholder-[#707070] focus:border-[#5B5FC7] focus:outline-none"
              />
            </div>
          </div>

          <div>
            <label className="block text-xs font-medium text-[#424242]" htmlFor="password">
              Password
            </label>
            <div className="relative mt-1.5">
              <Lock className="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-[#707070]" />
              <input
                id="password"
                type="password"
                required
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="••••••••"
                className="w-full rounded-md border border-[#C8C6C4] bg-white py-2 pl-9 pr-3.5 text-sm text-[#242424] placeholder-[#707070] focus:border-[#5B5FC7] focus:outline-none"
              />
            </div>
          </div>

          <button
            type="submit"
            disabled={submitting}
            className="mt-2 w-full rounded-md bg-[#5B5FC7] py-2.5 text-sm font-medium text-white shadow-xs transition hover:bg-[#4F52B2] disabled:opacity-60"
          >
            {submitting ? 'Signing in...' : 'Sign in'}
          </button>
        </form>

        <div className="mt-6 rounded-lg border border-[#EDEBE9] bg-[#FAFAFA] p-3 text-[11px] text-[#616161]">
          Protected by Argon2id password hashing, HttpOnly JWT session cookies, CSRF tokens, and login rate limiting.
        </div>
      </div>
    </div>
  );
}
