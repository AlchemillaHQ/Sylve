/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { browser } from '$app/environment';
import { storage } from '$lib';
import type { SecondFactorMethod } from '$lib/api/auth/twoFactor';
import { useSafeGoto } from '$lib/hooks/navigation.svelte';
import { UserPreferencesSchema, type JWTClaims, type UserPreferences } from '$lib/types/auth';
import type { APIResponse } from '$lib/types/common';
import { kvStorage } from '$lib/types/db';
import { apiRequestResult, handleAPIError } from '$lib/utils/http';
import { buildLoginOptions, isPasskeySupported, serializeCredential } from '$lib/utils/passkeys';
import { toast } from 'svelte-sonner';

const SYSTEM_HOSTNAME_NOT_CONFIGURED = 'system_hostname_not_configured';
const SYSTEM_HOSTNAME_NOT_CONFIGURED_MESSAGE =
	'System hostname is not configured. Set one and restart Sylve.';
const GUARD_BANNED = 'guard_banned';
const GUARD_BANNED_MESSAGE = 'Too many failed sign-ins from this address. Try again later.';

type JSONRecord = Record<string, unknown>;

function asJSONRecord(value: unknown): JSONRecord | null {
	return typeof value === 'object' && value !== null && !Array.isArray(value)
		? (value as JSONRecord)
		: null;
}

async function parseJSONResponse(response: Response): Promise<JSONRecord | null> {
	const contentType = response.headers.get('content-type') || '';
	if (!contentType.includes('application/json') && !contentType.includes('+json')) {
		return null;
	}

	try {
		return asJSONRecord(await response.json());
	} catch (_e: unknown) {
		return null;
	}
}

function readStringField(payload: unknown, field: string): string {
	const record = asJSONRecord(payload);
	if (!record) return '';

	const value = record[field];
	return typeof value === 'string' ? value : '';
}

function readRecordField(payload: unknown, field: string): JSONRecord | null {
	const record = asJSONRecord(payload);
	return record ? asJSONRecord(record[field]) : null;
}

function hasMissingHostname(payload: unknown): boolean {
	return (
		readStringField(payload, 'token').trim() !== '' &&
		readStringField(payload, 'hostname').trim() === ''
	);
}

function hasErrorCode(data: APIResponse, code: string): boolean {
	if (data.message === code) return true;

	const errors = Array.isArray(data.error) ? data.error : [data.error];
	return errors.some((error) => typeof error === 'string' && error.includes(code));
}

function showLoginFailure(
	data: APIResponse,
	path: string,
	httpStatus: number,
	fallback: string
): void {
	handleAPIError(data, {
		method: 'POST',
		path,
		httpStatus
	});

	let message = fallback;
	if (hasErrorCode(data, GUARD_BANNED)) {
		message = GUARD_BANNED_MESSAGE;
	} else if (hasErrorCode(data, SYSTEM_HOSTNAME_NOT_CONFIGURED)) {
		message = SYSTEM_HOSTNAME_NOT_CONFIGURED_MESSAGE;
	} else if (hasErrorCode(data, 'only_admin_allowed')) {
		message = 'Only admin users can log in';
	} else if (hasErrorCode(data, 'account_locked')) {
		message = 'This account is locked';
	} else if (hasErrorCode(data, 'account_name_taken')) {
		message =
			'A cluster-wide account has this name, so this node’s account can’t sign in. Ask an administrator to rename it';
	} else if (hasErrorCode(data, 'no_permissions')) {
		message = 'This account has no permissions in Sylve yet';
	} else if (hasErrorCode(data, 'password_auth_disabled')) {
		message = 'Password login is disabled for this account';
	} else if (hasErrorCode(data, 'pam_auth_disabled')) {
		message = 'PAM authentication is disabled';
	} else if (hasErrorCode(data, 'too_many_attempts')) {
		message = 'Too many login attempts. Please try again later';
	} else if (hasErrorCode(data, 'invalid_second_factor')) {
		message = 'That code isn’t right';
	} else if (hasErrorCode(data, 'second_factor_expired')) {
		message = 'The sign-in expired, please log in again';
	}

	toast.error(message, {
		position: 'bottom-center'
	});
}

function applySuccessfulLogin(payload: unknown): boolean {
	const hostname = readStringField(payload, 'hostname').trim();
	const token = readStringField(payload, 'token');

	if (!hostname || !token.trim()) {
		return false;
	}

	storage.localHostname = hostname;
	storage.hostname = hostname;
	storage.nodeId = readStringField(payload, 'nodeId');
	storage.token = token;

	return true;
}

async function clearCachedAPIData() {
	try {
		await kvStorage.clear();
	} catch (error) {
		console.warn('Failed to clear cached API data', error);
	}
}

export type SecondFactorChallenge = { requestId: string; expiresAt: string };
export type SecondFactorOutcome = 'ok' | 'retry' | 'restart';

function readSecondFactor(responseData: JSONRecord | null): SecondFactorChallenge | null {
	if (readStringField(responseData, 'message') !== 'second_factor_required') return null;
	const data = readRecordField(responseData, 'data');
	const requestId = readStringField(data, 'requestId');
	return requestId ? { requestId, expiresAt: readStringField(data, 'expiresAt') } : null;
}

function warnAboutRecoveryCodes(payload: unknown): void {
	const left = asJSONRecord(payload)?.recoveryCodesLeft;
	if (typeof left !== 'number' || left > 3) return;
	toast.warning(
		left === 0
			? 'That was your last recovery code. Create new ones from the account menu.'
			: `${left} recovery ${left === 1 ? 'code' : 'codes'} left. Create new ones from the account menu.`,
		{ position: 'bottom-center', duration: 10000 }
	);
}

export async function finishSecondFactor(
	requestId: string,
	method: SecondFactorMethod,
	code: string
): Promise<SecondFactorOutcome> {
	const path = '/api/auth/login/2fa';
	try {
		const response = await fetch(path, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ requestId, method, code: code.trim() })
		});
		const responseData = await parseJSONResponse(response);

		if (response.status === 200 && responseData) {
			if (applySuccessfulLogin(responseData.data)) {
				warnAboutRecoveryCodes(responseData.data);
				await clearCachedAPIData();
				return 'ok';
			}
			toast.error(
				hasMissingHostname(responseData.data)
					? SYSTEM_HOSTNAME_NOT_CONFIGURED_MESSAGE
					: 'Invalid response received',
				{ position: 'bottom-center' }
			);
			return 'restart';
		}

		const data = (responseData || {}) as APIResponse;
		showLoginFailure(data, path, response.status, 'Authentication failed');
		return hasErrorCode(data, 'invalid_second_factor') || hasErrorCode(data, 'validation_error')
			? 'retry'
			: 'restart';
	} catch (error) {
		console.error('Second factor error:', error);
		toast.error('Fatal error logging in, check logs!', { position: 'bottom-center' });
		return 'retry';
	}
}

export async function login(
	username: string,
	password: string,
	authType: string,
	remember: boolean
): Promise<boolean | SecondFactorChallenge> {
	try {
		if (username === '' || password === '') {
			toast.error('Credentials are required', {
				position: 'bottom-center'
			});

			return false;
		}

		if (authType === '') {
			toast.error('Authentication type is required', {
				position: 'bottom-center'
			});

			return false;
		}

		const response = await fetch('/api/auth/login', {
			method: 'POST',
			headers: {
				'Content-Type': 'application/json'
			},
			body: JSON.stringify({
				username,
				password,
				authType,
				remember
			})
		});

		const responseData = await parseJSONResponse(response);

		if (response.status === 200 && responseData) {
			const secondFactor = readSecondFactor(responseData);
			if (secondFactor) return secondFactor;
			if (applySuccessfulLogin(responseData.data)) {
				await clearCachedAPIData();
				return true;
			} else {
				toast.error(
					hasMissingHostname(responseData.data)
						? SYSTEM_HOSTNAME_NOT_CONFIGURED_MESSAGE
						: 'Invalid response received',
					{
						position: 'bottom-center'
					}
				);
			}

			return false;
		}

		const data = (responseData || {}) as APIResponse;
		showLoginFailure(data, '/api/auth/login', response.status, 'Authentication failed');

		return false;
	} catch (error) {
		console.error('Login error:', error);
		toast.error('Fatal error logging in, check logs!', {
			position: 'bottom-center'
		});
		return false;
	}

	return false;
}

export type LoginRealm = { name: string; label: string; default: boolean };

export async function getLoginConfig(): Promise<{ pamEnabled: boolean; realms: LoginRealm[] }> {
	try {
		// The login form waits for this, so a hung request mustn't keep it hidden.
		const response = await fetch('/api/auth/login/config', {
			method: 'GET',
			signal: AbortSignal.timeout(5000)
		});

		const responseData = await parseJSONResponse(response);
		const config = readRecordField(responseData, 'data');
		if (response.status === 200 && config && typeof config.pamEnabled === 'boolean') {
			const realms = Array.isArray(config.realms)
				? config.realms.flatMap((value) => {
						const name = readStringField(value, 'name');
						return name
							? [
									{
										name,
										label: readStringField(value, 'label') || name,
										default: asJSONRecord(value)?.default === true
									}
								]
							: [];
					})
				: [];
			return { pamEnabled: config.pamEnabled, realms };
		}
	} catch (error) {
		console.warn('Failed to load login config', error);
	}

	return { pamEnabled: true, realms: [] };
}

const OIDC_RETURN_PATH_KEY = 'sylve-oidc-return-path';
export const OIDC_CALLBACK_PATH = '/oidc/callback';

function showOIDCFailure(data: APIResponse, path: string, httpStatus: number): void {
	handleAPIError(data, { method: 'POST', path, httpStatus });

	const messages: Record<string, string> = {
		[GUARD_BANNED]: GUARD_BANNED_MESSAGE,
		user_not_registered_in_sylve: 'This account is not registered in Sylve',
		no_permissions: 'This account has no permissions in Sylve yet',
		account_locked: 'This account is locked',
		oidc_login_expired: 'The sign-in expired, please try again',
		oidc_acr_not_met: 'The identity provider did not confirm the required authentication',
		oidc_domain_not_allowed: 'This account is not from an allowed domain',
		oidc_email_unverified: 'The identity provider hasn’t verified this account’s email',
		oidc_provider_unavailable: 'The identity provider is unavailable',
		oidc_realm_unavailable: 'This realm is not available',
		invalid_redirect_uri: 'Realm sign-in needs Sylve to be opened over HTTPS',
		oidc_exchange_failed:
			'The identity provider refused Sylve’s client credentials. Check the realm’s client ID and secret',
		oidc_id_token_invalid: 'The identity provider’s answer couldn’t be verified',
		oidc_claims_invalid: 'The identity provider sent account details Sylve couldn’t read',
		oidc_userinfo_failed: 'Sylve couldn’t read the account details from the identity provider',
		oidc_login_conflict: 'Another account already has this name, or a newer sign-in took over',
		oidc_login_pending: 'The sign-in is still being recorded. Try again in a moment',
		oidc_login_failed: 'Sylve couldn’t finish the sign-in. Try again',
		cluster_write_failed:
			'The cluster couldn’t record the sign-in. Check that enough nodes are online and try again',
		admin_required: 'Only administrators can sign in until this node finishes upgrading',
		node_leave_fenced: 'This node is leaving the cluster, so realm sign-in is paused here',
		node_readdress_fenced: 'This node is changing its address, so realm sign-in is paused here',
		[SYSTEM_HOSTNAME_NOT_CONFIGURED]: SYSTEM_HOSTNAME_NOT_CONFIGURED_MESSAGE
	};
	const code = Object.keys(messages).find((code) => hasErrorCode(data, code));
	toast.error(code ? messages[code] : 'Sign-in failed', { position: 'bottom-center' });
}

// Only a path on this origin, so the provider's round trip can't be turned into an open redirect.
function safeReturnPath(path: string | null): string {
	return path && path.startsWith('/') && !path.startsWith('//') && !path.startsWith('/\\')
		? path
		: '';
}

export async function startOIDCLogin(realm: string, returnPath: string): Promise<boolean> {
	const path = `/api/auth/oidc/${encodeURIComponent(realm)}/start`;
	try {
		const response = await fetch(path, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ redirectUri: window.location.origin + OIDC_CALLBACK_PATH })
		});
		const responseData = await parseJSONResponse(response);
		const url = readStringField(readRecordField(responseData, 'data'), 'url');
		if (response.status === 200 && url) {
			try {
				sessionStorage.setItem(OIDC_RETURN_PATH_KEY, safeReturnPath(returnPath));
			} catch {
				// Without storage the user lands on the default page.
			}
			window.location.assign(url);
			return true;
		}
		showOIDCFailure((responseData || {}) as APIResponse, path, response.status);
	} catch (error) {
		console.error('OIDC start error:', error);
		toast.error('Sign-in failed', { position: 'bottom-center' });
	}
	return false;
}

export function takeOIDCReturnPath(): string {
	try {
		const path = sessionStorage.getItem(OIDC_RETURN_PATH_KEY);
		sessionStorage.removeItem(OIDC_RETURN_PATH_KEY);
		return safeReturnPath(path);
	} catch {
		return '';
	}
}

export async function finishOIDCLogin(code: string, state: string): Promise<boolean> {
	const path = '/api/auth/oidc/callback';
	try {
		const response = await fetch(path, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ code, state })
		});
		const responseData = await parseJSONResponse(response);
		if (response.status === 200 && applySuccessfulLogin(responseData?.data)) {
			await clearCachedAPIData();
			return true;
		}
		showOIDCFailure((responseData || {}) as APIResponse, path, response.status);
	} catch (error) {
		console.error('OIDC callback error:', error);
		toast.error('Sign-in failed', { position: 'bottom-center' });
	}
	return false;
}

type LoginOptionsJSON = Parameters<typeof buildLoginOptions>[0];

function isLoginOptionsJSON(value: unknown): value is LoginOptionsJSON {
	const record = asJSONRecord(value);
	return record !== null && typeof record.challenge === 'string';
}

export async function loginWithPasskey(
	remember: boolean
): Promise<boolean | SecondFactorChallenge> {
	try {
		if (!isPasskeySupported()) {
			toast.error('Passkeys require HTTPS and browser WebAuthn support', {
				position: 'bottom-center'
			});
			return false;
		}

		const beginResponse = await fetch('/api/auth/passkeys/login/begin', {
			method: 'POST'
		});

		const beginResponseData = await parseJSONResponse(beginResponse);
		const beginData = readRecordField(beginResponseData, 'data');
		const requestId = readStringField(beginData, 'requestId');
		const publicKeyData = beginData?.publicKey;
		if (beginResponse.status !== 200 || !requestId || !isLoginOptionsJSON(publicKeyData)) {
			const data = (beginResponseData || {}) as APIResponse;
			handleAPIError(data, {
				method: 'POST',
				path: '/api/auth/passkeys/login/begin',
				httpStatus: beginResponse.status
			});
			toast.error(
				hasErrorCode(data, GUARD_BANNED)
					? GUARD_BANNED_MESSAGE
					: 'Passkey login could not be started',
				{
					position: 'bottom-center'
				}
			);
			return false;
		}

		const publicKey = buildLoginOptions(publicKeyData);
		const credential = await navigator.credentials.get({ publicKey });
		if (!credential || !(credential instanceof PublicKeyCredential)) {
			toast.error('Passkey authentication failed', {
				position: 'bottom-center'
			});
			return false;
		}

		const finishResponse = await fetch('/api/auth/passkeys/login/finish', {
			method: 'POST',
			headers: {
				'Content-Type': 'application/json'
			},
			body: JSON.stringify({
				requestId,
				credential: serializeCredential(credential),
				remember
			})
		});

		const finishResponseData = await parseJSONResponse(finishResponse);
		const finishData = finishResponseData?.data;
		const secondFactor =
			finishResponse.status === 200 ? readSecondFactor(finishResponseData) : null;
		if (secondFactor) return secondFactor;
		if (finishResponse.status === 200 && finishData) {
			if (applySuccessfulLogin(finishData)) {
				await clearCachedAPIData();
				return true;
			}

			if (hasMissingHostname(finishData)) {
				toast.error(SYSTEM_HOSTNAME_NOT_CONFIGURED_MESSAGE, {
					position: 'bottom-center'
				});
				return false;
			}
		}

		const data = (finishResponseData || {}) as APIResponse;
		showLoginFailure(
			data,
			'/api/auth/passkeys/login/finish',
			finishResponse.status,
			'Passkey authentication failed'
		);
		return false;
	} catch (error) {
		if (error instanceof DOMException && error.name === 'NotAllowedError') {
			toast.error('Passkey request cancelled or timed out', {
				position: 'bottom-center'
			});
			return false;
		}

		console.error('Passkey login error:', error);
		toast.error('Fatal error during passkey login', {
			position: 'bottom-center'
		});
		return false;
	}
}

export function getToken(): string | null {
	if (browser) {
		return storage.token;
	}

	return null;
}

export async function isTokenValid(): Promise<boolean> {
	if (!storage.token) {
		return false;
	}

	try {
		const response = await fetch('/api/health/basic', {
			headers: {
				Authorization: `Bearer ${storage.token}`
			}
		});

		const responseData = await parseJSONResponse(response);

		if (response.status < 400) {
			const hostname = readStringField(responseData, 'hostname');
			const nodeId = readStringField(responseData, 'nodeId');
			if (hostname) {
				storage.localHostname = hostname;
				if (!storage.hostname) {
					storage.hostname = hostname;
				}
			}
			if (nodeId) {
				storage.nodeId = nodeId;
			}
			return true;
		}
	} catch (_e: unknown) {
		return false;
	}

	return false;
}

export async function getUserPreferences(): Promise<UserPreferences | APIResponse> {
	return await apiRequestResult('/auth/preferences', UserPreferencesSchema, 'GET', undefined, {
		hostname: storage.localHostname || undefined
	});
}

export async function logOut(message?: string) {
	const token = storage.token;

	if (token) {
		storage.oldToken = token;
		void revokeJWT(token);
	}

	storage.token = '';
	storage.localHostname = '';
	storage.hostname = '';
	storage.nodeId = '';
	storage.enabledServices = null;
	storage.enabledServicesByHostname = {};

	if (browser) {
		localStorage.removeItem('token');
		localStorage.removeItem('localHostname');
		localStorage.removeItem('hostname');
		localStorage.removeItem('nodeId');
	}

	await clearCachedAPIData();

	if (message) {
		toast.success(message, {
			position: 'bottom-center'
		});
	}

	useSafeGoto('/', {
		replaceState: true,
		state: {
			loggedOut: true
		}
	});
}

export async function revokeJWT(token = storage.oldToken) {
	if (!token) return;

	try {
		await fetch('/api/auth/logout', {
			method: 'POST',
			headers: {
				Authorization: `Bearer ${token}`
			},
			keepalive: true
		});
	} catch (_e: unknown) {
		console.error('Failed to revoke JWT');
	} finally {
		if (storage.oldToken === token) {
			storage.oldToken = '';
		}
	}
}

export function getJWTClaims(): JWTClaims | null {
	const token = getToken();
	if (token) {
		try {
			return JSON.parse(atob(token.split('.')[1])) as JWTClaims;
		} catch {
			return null;
		}
	}

	return null;
}

export async function isInitialized(): Promise<boolean[]> {
	try {
		const response = await fetch('/api/health/basic', {
			headers: {
				Authorization: `Bearer ${storage.token}`
			}
		});

		const responseData = await parseJSONResponse(response);
		const data = readRecordField(responseData, 'data');

		if (response.status === 200 && data) {
			return [data.initialized === true, data.restarted === true];
		}
	} catch (_e: unknown) {
		return [false, false];
	}

	return [false, false];
}
