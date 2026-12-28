/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

const RESOLUTIONS: Record<string, string> = {
	claim_or_force_delete: 'Claim it on a target or force delete it',
	edit_policy: 'Change the policy’s source first',
	wait_for_transition: 'Wait for its transition to finish',
	remove_target: 'Remove this node from the policy’s targets',
	move_or_delete: 'Move its guest to another node or delete the policy'
};

export function peerRemovalHint(resolution: string | undefined): string {
	return RESOLUTIONS[resolution ?? ''] ?? '';
}
