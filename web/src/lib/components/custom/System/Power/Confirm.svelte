<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import {
		canManagePower,
		closePowerConfirm,
		powerActionIcon,
		powerBlockerText,
		powerConfirmCaption,
		powerConfirmSummary,
		powerDuration,
		powerGuestKey,
		powerGuestTypeLabel,
		powerPlanFromValue,
		powerPlanValue,
		powerReason,
		powerWarningTexts,
		usePowerPreflight
	} from '$lib/stores/power.svelte';
	import type { PowerAction } from '$lib/types/system/power';
	import Pending from './Pending.svelte';
	import PoolMapping from './PoolMapping.svelte';
	import { untrack } from 'svelte';

	let { node, action }: { node: string; action: PowerAction } = $props();

	const id = $props.id();
	const { check, reveal } = usePowerPreflight(
		untrack(() => node),
		untrack(() => action)
	);
	const kind = untrack(() => action);
	const canManage = $derived(canManagePower(node));
	const preflight = $derived(check.preflight);
	const blockers = $derived(preflight?.blockers ?? []);
	const planned = $derived(check.withMaintenance && preflight?.maintenance === true);
	const title = $derived(
		kind === 'maintenance'
			? `Put ${node} in maintenance?`
			: kind === 'reboot'
				? `Reboot ${node}?`
				: `Shut down ${node}?`
	);
</script>

<Dialog.Root
	open={reveal.open}
	onOpenChange={(open) => {
		if (!open) closePowerConfirm();
	}}
>
	<Dialog.Content
		class="flex max-h-[85vh] flex-col gap-4 overflow-hidden p-5 sm:max-w-2xl"
		controlsClass="top-5 right-4"
	>
		<Dialog.Header class="pr-8 text-left">
			<Dialog.Title>
				<SpanWithIcon icon={powerActionIcon(kind)} size="h-5 w-5" gap="gap-2" {title} />
			</Dialog.Title>
			<Dialog.Description>
				{powerConfirmSummary(kind, preflight, check.withMaintenance)}
			</Dialog.Description>
		</Dialog.Header>
		<div class="min-h-0 space-y-3 overflow-y-auto text-sm">
			{#if kind !== 'maintenance' && preflight?.clustered}
				<div class="grid gap-3 rounded-md border p-3 sm:grid-cols-2">
					<div class="flex items-start gap-2">
						<Checkbox
							id="{id}-maintenance"
							checked={check.maintenance}
							disabled={check.starting}
							onCheckedChange={(value) => check.setMaintenance(value === true)}
						/>
						<div class="grid gap-0.5">
							<Label for="{id}-maintenance">Enter maintenance first</Label>
							<p class="text-muted-foreground text-xs">
								Protected guests move to other nodes instead of going down, and the cluster keeps
								new guests off this node until maintenance ends.
							</p>
						</div>
					</div>
					{#if kind === 'reboot' && check.maintenance}
						<div class="flex items-start gap-2">
							<Checkbox
								id="{id}-exit"
								checked={check.exitAfterBoot}
								disabled={check.starting}
								onCheckedChange={(value) => (check.exitAfterBoot = value === true)}
							/>
							<div class="grid gap-0.5">
								<Label for="{id}-exit">Leave maintenance when it’s back</Label>
								<p class="text-muted-foreground text-xs">
									Turn this off to check the node first and end maintenance yourself.
								</p>
							</div>
						</div>
					{/if}
				</div>
			{/if}
			{#if kind === 'maintenance'}
				<div class="grid gap-1.5">
					<Label for="{id}-reason">Reason (optional)</Label>
					<Input
						id="{id}-reason"
						maxlength={512}
						placeholder="For example, replacing a disk"
						bind:value={check.reason}
						disabled={check.starting}
					/>
				</div>
			{/if}
			{#if !preflight}
				{#if check.error}
					<p class="flex items-center gap-2" role="alert">
						<span class="icon-[mdi--alert-circle-outline] text-destructive h-4 w-4 shrink-0"></span>
						<span class="text-destructive">{check.error}</span>
					</p>
				{:else}
					<Pending label="Checking guests and running tasks…" />
				{/if}
			{:else}
				{#if check.error}<p class="text-destructive" role="alert">{check.error}</p>{/if}
				{#if !preflight.supported}
					<p class="text-destructive" role="alert">{powerReason(preflight.reason)}</p>
				{:else if blockers.length}
					<div class="border-destructive/30 space-y-2 rounded-md border p-3" role="alert">
						<p class="text-destructive font-medium">
							{kind === 'maintenance'
								? 'Can’t enter maintenance yet'
								: kind === 'reboot'
									? 'Can’t reboot yet'
									: 'Can’t shut down yet'}
						</p>
						<ul class="list-disc space-y-1 pl-5">
							{#each blockers as blocker, index (index)}<li>{powerBlockerText(blocker)}</li>{/each}
						</ul>
						<p class="text-muted-foreground text-xs">
							Wait for these to finish. This list updates every few seconds.
						</p>
					</div>
				{/if}
				{#each powerWarningTexts(preflight, check.withMaintenance) as warning, index (index)}
					<p class="flex items-start gap-2 text-xs" role="status">
						<span class="icon-[mdi--alert-outline] mt-0.5 h-4 w-4 shrink-0 text-amber-500"></span>
						<span>{warning}</span>
					</p>
				{/each}
				{#if preflight.guests.length}
					<section class="space-y-2">
						<div class="max-h-72 overflow-auto rounded-md border">
							<table class="w-full text-left text-xs">
								<thead class="bg-muted text-muted-foreground sticky top-0 z-10">
									<tr>
										{#if !planned}<th class="px-3 py-1.5 font-medium">Step</th>{/if}
										<th class="px-3 py-1.5 font-medium">Guest</th>
										<th class="px-3 py-1.5 font-medium">Type</th>
										{#if planned}<th class="px-3 py-1.5 font-medium">Plan</th>{/if}
										<th class="px-3 py-1.5 font-medium">Waits up to</th>
										{#if !planned}<th class="px-3 py-1.5 font-medium">Starts at boot</th>{/if}
									</tr>
								</thead>
								<tbody class="divide-y">
									{#each preflight.guests as guest (powerGuestKey(guest))}
										{@const choice = check.choice(guest)}
										{@const options = check.planOptions(guest)}
										<tr>
											{#if !planned}<td class="px-3 py-1.5">{guest.step}</td>{/if}
											<td class="px-3 py-1.5 break-all">
												{guest.name || guest.guestId}
												<span class="text-muted-foreground">({guest.guestId})</span>
												{#if guest.policyId != null}
													<span
														class="icon-[mdi--shield-check-outline] text-muted-foreground ml-0.5 inline-block h-3.5 w-3.5 align-[-2px]"
														title="Protected by replication"
														aria-label="Protected by replication"
													></span>
												{/if}
											</td>
											<td class="px-3 py-1.5">{powerGuestTypeLabel(guest.guestType)}</td>
											{#if planned}
												<td class="px-2 py-1">
													{#if options.length > 1}
														<Select.Root
															type="single"
															value={powerPlanValue(choice)}
															onValueChange={(value) =>
																check.choose(guest, powerPlanFromValue(value))}
															disabled={check.starting}
														>
															<Select.Trigger
																class="h-7 w-full min-w-40 text-xs"
																aria-label="Plan for {guest.name || guest.guestId}"
															>
																<span class="truncate">
																	{options.find((option) => option.value === powerPlanValue(choice))
																		?.label ?? options[0].label}
																</span>
															</Select.Trigger>
															<Select.Content class="z-60">
																{#each options as option (option.value)}
																	<Select.Item value={option.value} label={option.label} />
																{/each}
															</Select.Content>
														</Select.Root>
													{:else}
														<span class={guest.note ? 'text-amber-600 dark:text-amber-400' : ''}>
															{options[0].label}
														</span>
													{/if}
													<PoolMapping {check} {guest} />
												</td>
											{/if}
											<td class="px-3 py-1.5">
												{choice.plan === 'stop' && guest.running
													? powerDuration(guest.timeoutSeconds)
													: '—'}
											</td>
											{#if !planned}
												<td class="px-3 py-1.5">{guest.startAtBoot ? 'Yes' : 'No'}</td>
											{/if}
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
						<p class="text-muted-foreground text-xs">{powerConfirmCaption(preflight)}</p>
					</section>
				{/if}
			{/if}
		</div>
		<Dialog.Footer>
			<Button
				variant={kind === 'poweroff' ? 'destructive' : 'default'}
				disabled={!canManage || !check.ready || check.starting}
				title={canManage ? undefined : 'You don’t have permission to power this node off.'}
				onclick={() => check.start()}
			>
				{check.starting
					? 'Starting…'
					: kind === 'maintenance'
						? 'Enter maintenance'
						: kind === 'reboot'
							? 'Reboot'
							: 'Shut down'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
