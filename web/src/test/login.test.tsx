import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { AuthProvider } from '../auth';
import LoginPage from '../pages/Login';

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe('login page', () => {
  it('shows an error when the server rejects the credentials', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(JSON.stringify({ error: { code: 'InvalidCredentials', message: 'invalid username or password' } }), { status: 401, headers: { 'Content-Type': 'application/json' } })),
    );
    render(
      <AuthProvider>
        <LoginPage />
      </AuthProvider>,
    );
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'wrong-password' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(screen.getByText('invalid username or password')).toBeInTheDocument());
    expect(localStorage.getItem('bowline.token')).toBeNull();
  });

  it('stores the token and loads the profile on success', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/auth/login')) {
        return new Response(JSON.stringify({ token: 'tok-123', expiresAt: new Date(Date.now() + 3600_000).toISOString(), user: { name: 'admin', displayName: 'Administrator', roles: ['cluster-admin'] } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (url.endsWith('/api/v1/auth/me')) {
        return new Response(JSON.stringify({ user: { name: 'admin', displayName: 'Administrator', type: 'user', roles: ['cluster-admin'] }, permissions: { '*': ['*'] } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      return new Response('{}', { status: 404 });
    });
    vi.stubGlobal('fetch', fetchMock);
    render(
      <AuthProvider>
        <LoginPage />
      </AuthProvider>,
    );
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'secret-pass' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(localStorage.getItem('bowline.token')).toBe('tok-123'));
    expect(fetchMock).toHaveBeenCalled();
  });
});
