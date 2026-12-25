import { useQuery } from "@tanstack/react-query";
import { ExternalLink, RefreshCw, Sparkles } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { useAuth } from "../contexts/AuthContext";
import { versionAPI } from "../utils/api";
import ModalPortal from "./ui/ModalPortal";

// Closing the modal calls `acceptReleaseNotes`, so the version is marked read.
const ReleaseNotesModal = ({ isOpen, onAccept }) => {
	const { acceptReleaseNotes } = useAuth();
	const [isAccepting, setIsAccepting] = useState(false);

	const { data: versionInfo } = useQuery({
		queryKey: ["versionInfo"],
		queryFn: () => versionAPI.getCurrent().then((res) => res.data),
		staleTime: 300000,
	});

	const { data: releaseNotes, isLoading } = useQuery({
		queryKey: ["releaseNotes", versionInfo?.version],
		queryFn: async () => {
			if (!versionInfo?.version) return null;
			const response = await fetch(
				`/api/v1/release-notes/${versionInfo.version}`,
				{ credentials: "include" },
			);
			return response.json();
		},
		enabled: isOpen && !!versionInfo?.version,
	});

	const handleAccept = useCallback(async () => {
		const currentVersion = versionInfo?.version;
		if (!currentVersion) {
			onAccept();
			return;
		}
		setIsAccepting(true);
		try {
			const result = await acceptReleaseNotes(currentVersion);
			if (!result.success) {
				console.error("Failed to accept release notes:", result.error);
			}
			onAccept();
		} catch (error) {
			console.error("Error accepting release notes:", error);
			onAccept();
		} finally {
			setIsAccepting(false);
		}
	}, [versionInfo?.version, acceptReleaseNotes, onAccept]);

	const handleClose = useCallback(async () => {
		await handleAccept();
	}, [handleAccept]);

	useEffect(() => {
		if (!isOpen) return;
		const onKeyDown = (e) => {
			if (e.key === "Escape") {
				handleClose();
			}
		};
		window.addEventListener("keydown", onKeyDown);
		return () => window.removeEventListener("keydown", onKeyDown);
	}, [isOpen, handleClose]);

	if (!isOpen) return null;

	const currentVersion = versionInfo?.version || "unknown";
	const hasReleaseNotes = releaseNotes?.exists && releaseNotes?.content;

	const modal = (
		<div className="fixed inset-0 z-[120] overflow-y-auto">
			<div className="flex items-center justify-center min-h-screen pt-4 px-4 pb-20 text-center sm:block sm:p-0">
				<button
					type="button"
					className="fixed inset-0 bg-secondary-500 bg-opacity-75 transition-opacity cursor-default"
					onClick={handleClose}
					aria-label="Close modal"
				/>

				{/* Wider than the standard max-w-2xl modal: release notes are a
				    document, not a form, and the tables need the room. */}
				<div className="inline-block align-bottom bg-white dark:bg-secondary-800 rounded-lg text-left overflow-hidden shadow-xl transform transition-all sm:my-8 sm:align-middle sm:max-w-4xl sm:w-full">
					<div className="bg-white dark:bg-secondary-800 px-4 pt-5 pb-4 sm:p-6 sm:pb-4">
						{/* Header */}
						<div className="flex items-center justify-between mb-4">
							<div className="flex items-center gap-2">
								<Sparkles className="h-5 w-5 text-primary-600 dark:text-primary-400" />
								<h3 className="text-lg font-medium text-secondary-900 dark:text-white">
									What's New
								</h3>
								<span className="text-xs bg-primary-100 dark:bg-primary-900 text-primary-800 dark:text-primary-200 px-2 py-1 rounded font-medium">
									v{currentVersion}
								</span>
							</div>
							<button
								type="button"
								onClick={handleClose}
								disabled={isAccepting}
								className="inline-flex items-center px-3 py-1.5 text-sm font-medium text-secondary-700 dark:text-white bg-secondary-100 dark:bg-secondary-700 border border-secondary-300 dark:border-secondary-600 rounded-md hover:bg-secondary-200 dark:hover:bg-secondary-600 focus:outline-none focus:ring-2 focus:ring-offset-2 focus:ring-secondary-500 transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
								aria-label="Close"
							>
								Close
							</button>
						</div>

						<div className="max-h-[60vh] overflow-y-auto pr-2">
							{isLoading ? (
								<div className="flex items-center justify-center py-12">
									<RefreshCw className="h-8 w-8 animate-spin text-primary-600" />
								</div>
							) : hasReleaseNotes ? (
								<div className="prose prose-sm dark:prose-invert max-w-none">
									<ReactMarkdown
										// Tables, strikethrough and autolinks are GitHub
										// Flavoured Markdown, not CommonMark. Without this the
										// release-note tables render as literal pipe characters.
										remarkPlugins={[remarkGfm]}
										components={{
											h1: ({ node, ...props }) => (
												<h1
													className="text-xl font-bold text-secondary-900 dark:text-white mb-3 mt-2"
													{...props}
												/>
											),
											h2: ({ node, ...props }) => (
												<h2
													className="text-lg font-semibold text-secondary-900 dark:text-white mt-5 mb-2"
													{...props}
												/>
											),
											h3: ({ node, ...props }) => (
												<h3
													className="text-base font-medium text-secondary-900 dark:text-white mt-4 mb-2"
													{...props}
												/>
											),
											p: ({ node, ...props }) => (
												<p
													className="text-sm text-secondary-600 dark:text-white mb-2 leading-relaxed"
													{...props}
												/>
											),
											ul: ({ node, ...props }) => (
												<ul
													className="list-disc list-inside text-sm text-secondary-600 dark:text-white mb-3 space-y-1.5 ml-2"
													{...props}
												/>
											),
											li: ({ node, ...props }) => (
												<li className="ml-2" {...props} />
											),
											strong: ({ node, ...props }) => (
												<strong
													className="font-semibold text-secondary-900 dark:text-white"
													{...props}
												/>
											),
											code: ({ node, ...props }) => (
												<code
													className="bg-secondary-100 dark:bg-secondary-700 px-1.5 py-0.5 rounded text-xs font-mono"
													{...props}
												/>
											),
											hr: ({ node, ...props }) => (
												<hr
													className="my-4 border-secondary-200 dark:border-secondary-600"
													{...props}
												/>
											),
											h4: ({ node, ...props }) => (
												<h4
													className="text-sm font-semibold text-secondary-900 dark:text-white mt-3 mb-1.5"
													{...props}
												/>
											),
											ol: ({ node, ...props }) => (
												<ol
													className="list-decimal list-inside text-sm text-secondary-600 dark:text-white mb-3 space-y-1.5 ml-2"
													{...props}
												/>
											),
											a: ({ node, ...props }) => (
												<a
													className="text-primary-600 dark:text-primary-400 hover:text-primary-700 dark:hover:text-primary-300 underline"
													target="_blank"
													rel="noopener noreferrer"
													{...props}
												/>
											),
											blockquote: ({ node, ...props }) => (
												<blockquote
													className="border-l-4 border-secondary-300 dark:border-secondary-600 pl-3 my-3 text-sm text-secondary-600 dark:text-secondary-300 italic"
													{...props}
												/>
											),
											// The inline `code` styling above would double up
											// inside a fenced block, so it is neutralised here.
											pre: ({ node, ...props }) => (
												<pre
													className="bg-secondary-100 dark:bg-secondary-900 rounded-md p-3 mb-3 overflow-x-auto text-xs font-mono text-secondary-800 dark:text-secondary-100 [&>code]:bg-transparent [&>code]:p-0"
													{...props}
												/>
											),
											// Wide tables scroll inside their own container
											// rather than stretching the modal.
											table: ({ node, ...props }) => (
												<div className="overflow-x-auto mb-4 rounded-md border border-secondary-200 dark:border-secondary-600">
													<table
														className="min-w-full divide-y divide-secondary-200 dark:divide-secondary-600"
														{...props}
													/>
												</div>
											),
											thead: ({ node, ...props }) => (
												<thead
													className="bg-secondary-50 dark:bg-secondary-700"
													{...props}
												/>
											),
											tbody: ({ node, ...props }) => (
												<tbody
													className="bg-white dark:bg-secondary-800 divide-y divide-secondary-200 dark:divide-secondary-600"
													{...props}
												/>
											),
											tr: ({ node, ...props }) => (
												<tr
													className="hover:bg-secondary-50 dark:hover:bg-secondary-700 transition-colors"
													{...props}
												/>
											),
											th: ({ node, ...props }) => (
												<th
													className="px-3 sm:px-4 py-2 text-left text-xs font-medium text-secondary-500 dark:text-white uppercase tracking-wider"
													{...props}
												/>
											),
											td: ({ node, ...props }) => (
												<td
													className="px-3 sm:px-4 py-2 align-top text-sm text-secondary-900 dark:text-white"
													{...props}
												/>
											),
										}}
									>
										{releaseNotes.content}
									</ReactMarkdown>
								</div>
							) : (
								<div className="text-center py-12">
									<p className="text-sm text-secondary-600 dark:text-white">
										No release notes available for this version.
									</p>
								</div>
							)}
						</div>
					</div>

					<div className="bg-secondary-50 dark:bg-secondary-700 px-4 py-3 sm:px-6">
						<a
							href="https://github.com/vmhomelab/PatchMon/commits/main"
							target="_blank"
							rel="noopener noreferrer"
							className="inline-flex items-center gap-1.5 text-sm font-medium text-primary-600 dark:text-primary-400 hover:text-primary-700 dark:hover:text-primary-300 transition-colors min-h-[44px]"
						>
							All changes
							<ExternalLink className="h-4 w-4" />
						</a>
					</div>
				</div>
			</div>
		</div>
	);

	return <ModalPortal>{modal}</ModalPortal>;
};

export default ReleaseNotesModal;
