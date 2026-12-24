/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import { apiRequest, type NodeAPIRequestOptions } from '$lib/utils/http';
import { z } from 'zod/v4';

export const TwoFactorStatusSchema = z.object({
	eligible: z.boolean(),
	enabled: z.boolean(),
	sharedAcrossCluster: z.boolean(),
	recoveryCodesLeft: z.number().int(),
	signInBlockedUntil: z.string().optional()
});

export const TOTPEnrollmentSchema = z.object({
	requestId: z.string(),
	secret: z.string(),
	uri: z.string(),
	expiresAt: z.string()
});

export const RecoveryCodesSchema = z.object({
	recoveryCodes: z.array(z.string())
});

export type TwoFactorStatus = z.infer<typeof TwoFactorStatusSchema>;
export type TOTPEnrollment = z.infer<typeof TOTPEnrollmentSchema>;
export type SecondFactorMethod = 'totp' | 'recovery';

function sensitive(signal?: AbortSignal) {
	return { preserveErrors: true, sensitive: true, signal };
}

export async function getTwoFactorStatus(
	signal?: AbortSignal
): Promise<TwoFactorStatus | APIResponse> {
	return await apiRequest('/auth/2fa', TwoFactorStatusSchema, 'GET', undefined, sensitive(signal));
}

export async function beginTOTPEnrollment(
	password: string,
	signal?: AbortSignal
): Promise<TOTPEnrollment | APIResponse> {
	return await apiRequest(
		'/auth/2fa/enroll/begin',
		TOTPEnrollmentSchema,
		'POST',
		{ password },
		sensitive(signal)
	);
}

export async function finishTOTPEnrollment(
	requestId: string,
	code: string,
	signal?: AbortSignal
): Promise<z.infer<typeof RecoveryCodesSchema> | APIResponse> {
	return await apiRequest(
		'/auth/2fa/enroll/finish',
		RecoveryCodesSchema,
		'POST',
		{ requestId, code },
		sensitive(signal)
	);
}

export async function regenerateRecoveryCodes(
	code: string,
	signal?: AbortSignal
): Promise<z.infer<typeof RecoveryCodesSchema> | APIResponse> {
	return await apiRequest(
		'/auth/2fa/recovery-codes',
		RecoveryCodesSchema,
		'POST',
		{ code },
		sensitive(signal)
	);
}

export async function disableTwoFactor(
	method: SecondFactorMethod,
	code: string,
	signal?: AbortSignal
): Promise<APIResponse> {
	return await apiRequest(
		'/auth/2fa/disable',
		APIResponseSchema,
		'POST',
		{ method, code },
		sensitive(signal)
	);
}

function userPath(userId: number, rest = ''): string {
	return `/auth/users/${encodeURIComponent(String(userId))}/2fa${rest}`;
}

function sensitiveOn(options: NodeAPIRequestOptions) {
	return { ...options, preserveErrors: true, sensitive: true };
}

export async function getUserTwoFactorStatus(
	userId: number,
	options: NodeAPIRequestOptions = {}
): Promise<TwoFactorStatus | APIResponse> {
	return await apiRequest(
		userPath(userId),
		TwoFactorStatusSchema,
		'GET',
		undefined,
		sensitiveOn(options)
	);
}

export async function beginUserTOTPEnrollment(
	userId: number,
	options: NodeAPIRequestOptions = {}
): Promise<TOTPEnrollment | APIResponse> {
	return await apiRequest(
		userPath(userId, '/enroll/begin'),
		TOTPEnrollmentSchema,
		'POST',
		undefined,
		sensitiveOn(options)
	);
}

export async function finishUserTOTPEnrollment(
	userId: number,
	requestId: string,
	code: string,
	options: NodeAPIRequestOptions = {}
): Promise<z.infer<typeof RecoveryCodesSchema> | APIResponse> {
	return await apiRequest(
		userPath(userId, '/enroll/finish'),
		RecoveryCodesSchema,
		'POST',
		{ requestId, code },
		sensitiveOn(options)
	);
}

export async function regenerateUserRecoveryCodes(
	userId: number,
	options: NodeAPIRequestOptions = {}
): Promise<z.infer<typeof RecoveryCodesSchema> | APIResponse> {
	return await apiRequest(
		userPath(userId, '/recovery-codes'),
		RecoveryCodesSchema,
		'POST',
		undefined,
		sensitiveOn(options)
	);
}

export async function unlockUserSignIn(
	userId: number,
	options: NodeAPIRequestOptions = {}
): Promise<APIResponse> {
	return await apiRequest(
		userPath(userId, '/unlock'),
		APIResponseSchema,
		'POST',
		undefined,
		sensitiveOn(options)
	);
}

export async function resetUserTwoFactor(
	userId: number,
	options: NodeAPIRequestOptions = {}
): Promise<APIResponse> {
	return await apiRequest(
		userPath(userId),
		APIResponseSchema,
		'DELETE',
		undefined,
		sensitiveOn(options)
	);
}

const MESSAGES: Record<string, string> = {
	password_incorrect: 'That password isn’t right.',
	invalid_second_factor: 'That code isn’t right. Check that your device’s clock is correct.',
	two_factor_enrollment_expired: 'The setup expired. Start again.',
	two_factor_already_enabled: 'Two-factor authentication is already on.',
	two_factor_not_enabled: 'Two-factor authentication is already off.',
	two_factor_not_eligible: 'This account can’t use two-factor authentication.',
	too_many_attempts: 'Too many attempts. Try again later.',
	use_account_settings: 'Change your own two-factor authentication from your account menu.',
	permission_denied: 'You don’t have permission to change this account.',
	superuser_required: 'Only a superuser can change this account.',
	user_not_found: 'This user no longer exists.',
	invalid_request_payload: 'Check what you entered and try again.',
	cluster_protocol_outdated:
		'Every node in the cluster has to be upgraded before two-factor authentication can change for this account.',
	acl_writes_unavailable: 'The cluster isn’t accepting changes right now. Try again shortly.'
};

export function cleanSecondFactorCode(method: SecondFactorMethod, value: string): string {
	return method === 'totp'
		? value.replace(/\D/g, '').slice(0, 6)
		: value.replace(/\s/g, '').slice(0, 11);
}

export function twoFactorError(
	response: Pick<APIResponse, 'message' | 'error'>,
	fallback: string
): string {
	const errors = Array.isArray(response.error) ? response.error : [response.error ?? ''];
	const text = [response.message ?? '', ...errors].join(' ');
	const code = Object.keys(MESSAGES).find((key) => text.includes(key));
	return code ? MESSAGES[code] : fallback;
}
