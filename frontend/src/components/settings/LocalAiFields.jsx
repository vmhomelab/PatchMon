import { useQuery } from "@tanstack/react-query";
import { Check, Loader2, RefreshCw } from "lucide-react";
import { useEffect, useState } from "react";
import { aiAPI } from "../../utils/api";

const URL_PLACEHOLDERS = {
	ollama: "http://192.168.1.50:11434",
	custom: "http://192.168.1.50:1234/v1",
};

const inputClass =
	"w-full px-3 py-2 bg-white dark:bg-secondary-900 border border-secondary-300 dark:border-secondary-600 rounded-md text-secondary-900 dark:text-white focus:ring-2 focus:ring-primary-500 focus:border-primary-500";
const labelClass =
	"block text-sm font-medium text-secondary-700 dark:text-white mb-1";
const hintClass = "mt-1 text-xs text-secondary-500 dark:text-white";
const saveClass =
	"px-4 py-2 bg-primary-600 text-white rounded-md hover:bg-primary-700 disabled:opacity-50 disabled:cursor-not-allowed flex items-center gap-2";

const isLoopback = (url) =>
	/^(https?:\/\/)?(localhost|127\.\d+\.\d+\.\d+|\[::1\])(?=[:/]|$)/i.test(
		url.trim(),
	);

// Address and model of a self-hosted AI server. The model list comes from the
// server itself; a name can still be typed when the server offers no list.
const LocalAiFields = ({ provider, baseUrl, model, onSave, isSaving }) => {
	const [urlInput, setUrlInput] = useState(baseUrl);
	const [modelInput, setModelInput] = useState(model);

	useEffect(() => setUrlInput(baseUrl), [baseUrl]);
	useEffect(() => setModelInput(model), [model]);

	const {
		data: models = [],
		error,
		isFetching,
		refetch,
	} = useQuery({
		queryKey: ["aiModels", provider, baseUrl],
		queryFn: () => aiAPI.getModels().then((res) => res.data.models),
		enabled: !!baseUrl,
		retry: false,
		refetchOnWindowFocus: false,
	});

	const hasList = models.length > 0;

	return (
		<>
			<form
				onSubmit={(e) => {
					e.preventDefault();
					onSave({ ai_base_url: urlInput.trim() });
				}}
			>
				<label htmlFor="ai-base-url" className={labelClass}>
					Server URL
				</label>
				<div className="flex gap-2">
					<input
						id="ai-base-url"
						type="text"
						value={urlInput}
						onChange={(e) => setUrlInput(e.target.value)}
						placeholder={URL_PLACEHOLDERS[provider]}
						className={inputClass}
					/>
					<button
						type="submit"
						disabled={
							!urlInput.trim() || urlInput.trim() === baseUrl || isSaving
						}
						className={saveClass}
					>
						<Check className="h-4 w-4" />
						Save
					</button>
				</div>
				<p className={hintClass}>
					The Patchhaven server connects to this address, not your browser.
				</p>
				{isLoopback(urlInput) && (
					<p className="mt-1 text-xs text-amber-600 dark:text-amber-400">
						If Patchhaven runs in Docker, localhost is the Patchhaven container
						itself. Use the IP address of the machine that runs the model, or
						host.docker.internal.
					</p>
				)}
			</form>

			<form
				onSubmit={(e) => {
					e.preventDefault();
					onSave({ ai_model: modelInput.trim() });
				}}
			>
				<label htmlFor="ai-model" className={labelClass}>
					Model
				</label>
				<div className="flex gap-2">
					{hasList ? (
						<select
							id="ai-model"
							value={model}
							onChange={(e) => onSave({ ai_model: e.target.value })}
							disabled={isSaving}
							className={inputClass}
						>
							{!model && <option value="">Select a model</option>}
							{model && !models.some((m) => m.id === model) && (
								<option value={model}>{model} (not on the server)</option>
							)}
							{models.map((m) => (
								<option key={m.id} value={m.id}>
									{m.name}
								</option>
							))}
						</select>
					) : (
						<>
							<input
								id="ai-model"
								type="text"
								value={modelInput}
								onChange={(e) => setModelInput(e.target.value)}
								placeholder="hermes3:8b"
								disabled={!baseUrl}
								className={inputClass}
							/>
							<button
								type="submit"
								disabled={
									!modelInput.trim() || modelInput.trim() === model || isSaving
								}
								className={saveClass}
							>
								<Check className="h-4 w-4" />
								Save
							</button>
						</>
					)}
					<button
						type="button"
						onClick={() => refetch()}
						disabled={!baseUrl || isFetching}
						title="Reload models from the server"
						aria-label="Reload models from the server"
						className="px-3 py-2 bg-secondary-100 dark:bg-secondary-700 text-secondary-700 dark:text-secondary-200 rounded-md hover:bg-secondary-200 dark:hover:bg-secondary-600 disabled:opacity-50 disabled:cursor-not-allowed"
					>
						{isFetching ? (
							<Loader2 className="h-4 w-4 animate-spin" />
						) : (
							<RefreshCw className="h-4 w-4" />
						)}
					</button>
				</div>
				{!baseUrl && (
					<p className={hintClass}>
						Save the server URL to load the available models
					</p>
				)}
				{error && !isFetching && (
					<p className="mt-1 text-xs text-red-600 dark:text-red-400">
						Could not load models:{" "}
						{error.response?.data?.error || "no answer from Patchhaven"}
					</p>
				)}
				{baseUrl && !error && !isFetching && !hasList && (
					<p className={hintClass}>
						The server lists no models yet. Install one there, or type its name.
					</p>
				)}
			</form>
		</>
	);
};

export default LocalAiFields;
