<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { beforeNavigate } from '$app/navigation';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import {
		cancelGuestActionConfirmation,
		finishGuestActionConfirmation,
		guestActionConfirmation
	} from '$lib/stores/guest-actions.svelte';
	import { onDestroy } from 'svelte';
	import { cluster, loadCluster } from './cluster.svelte';

	const ACTIONS = {
		start: {
			label: 'Start',
			icon: 'icon-[lucide--play]',
			effect: 'It boots with its current settings.'
		},
		shutdown: {
			label: 'Shut Down',
			icon: 'icon-[lucide--power]',
			effect: 'The guest is asked to shut down, and its running workloads stop.'
		},
		reboot: {
			label: 'Reboot',
			icon: 'icon-[lucide--rotate-ccw]',
			effect: 'The guest restarts, and its running workloads are interrupted.'
		},
		restart: {
			label: 'Restart',
			icon: 'icon-[lucide--rotate-ccw]',
			effect: 'It restarts, and its running workloads are interrupted.'
		},
		stop: {
			label: 'Stop',
			icon: 'icon-[lucide--square]',
			effect: 'It stops at once. Unsaved data may be lost.'
		},
		'force-stop': {
			label: 'Force Stop',
			icon: 'icon-[lucide--octagon-x]',
			effect: 'It’s powered off at once, without shutting down. Unsaved data may be lost.'
		},
		kill: {
			label: 'Kill',
			icon: 'icon-[lucide--octagon-x]',
			effect: 'Its processes are killed at once. Unsaved data may be lost.'
		},
		update: {
			label: 'Update',
			icon: 'icon-[lucide--download]',
			effect:
				'Pulls the newer image and recreates it, keeping its data. Its running workloads are restarted.'
		}
	};

	let target = $derived(guestActionConfirmation.pending);
	let action = $derived(target ? ACTIONS[target.action] : null);
	let harsh = $derived(target ? ['stop', 'force-stop', 'kill'].includes(target.action) : false);

	void loadCluster();

	beforeNavigate(cancelGuestActionConfirmation);
	onDestroy(cancelGuestActionConfirmation);
</script>

{#if target && action}
	<AlertDialog.Root
		open
		onOpenChange={(open) => {
			if (!open) finishGuestActionConfirmation(false);
		}}
	>
		<AlertDialog.Content class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0">
			<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
				<AlertDialog.Header class="min-w-0 text-left">
					<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="{action.icon} {harsh
								? 'text-destructive'
								: 'text-zen-highlight-foreground'} size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">{action.label} {target.name}?</span>
					</AlertDialog.Title>
				</AlertDialog.Header>
				<AlertDialog.Cancel>
					{#snippet child({ props })}
						<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0">
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</AlertDialog.Cancel>
			</div>
			<div class="min-h-0 flex-1 overflow-y-auto p-4">
				<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
					{action.effect}
					{#if cluster.enabled}
						<span class="text-muted-foreground">
							It runs on <span class="text-foreground font-medium break-all">{target.hostname}</span
							>.
						</span>
					{/if}
				</AlertDialog.Description>
			</div>
			<AlertDialog.Footer class="shrink-0 border-t p-4">
				<Button
					variant={harsh ? 'destructive' : 'default'}
					onclick={() => finishGuestActionConfirmation(true)}
				>
					{action.label}
				</Button>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
{/if}
