import { randomBytes } from 'crypto';
import { NextResponse } from 'next/server';
import type { StateObject } from '@/modules/auth/type';

export async function GET(request: Request) {
  const { searchParams } = new URL(request.url);
  const stateObject: StateObject = {
    csrf: randomBytes(32).toString('hex'),
    redirect_url: searchParams.get('redirect_url') ?? '/',
  };
  const state = Buffer.from(JSON.stringify(stateObject)).toString('base64url');

  const params = new URLSearchParams({
    client_id: process.env.NEXT_PUBLIC_OAUTH2_CLIENT_ID!,
    redirect_uri: process.env.NEXT_PUBLIC_OAUTH2_REDIRECT_URI!,
    response_type: 'code',
    scope: process.env.NEXT_PUBLIC_OAUTH2_SCOPE!,
    state,
  });
  const authUrl = `${process.env.NEXT_PUBLIC_OAUTH2_API_URL}/oauth2/auth?${params.toString()}`;
  const response = NextResponse.redirect(authUrl);
  response.cookies.set('state', state, {
    httpOnly: true,
    secure: process.env.NEXT_BASE_FE?.startsWith('https://') ?? false,
    maxAge: 60 * 5,
    path: '/',
    sameSite: 'lax',
  });
  return response;
}
