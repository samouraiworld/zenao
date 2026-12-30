import { AspectRatio } from "@radix-ui/react-aspect-ratio";
import { Loader2, AudioWaveform } from "lucide-react";
import { useTranslations } from "next-intl";
import { useState, useRef, useEffect, memo } from "react";

import PortfolioPreviewDialog from "../dialogs/portfolio-preview-dialog";
import PortfolioUploadVideoDialog from "../dialogs/portfolio-upload-video-dialog";
import { Web3Image } from "../widgets/images/web3-image";
import EmptyList from "../widgets/lists/empty-list";
import {
  AUDIO_FILE_SIZE_LIMIT,
  AUDIO_FILE_SIZE_LIMIT_MB,
  IMAGE_FILE_SIZE_LIMIT,
  IMAGE_FILE_SIZE_LIMIT_MB,
} from "../features/event/constants";
import { MarkdownPreview } from "../widgets/markdown-preview";
import { UploadMediasButtons } from "./upload-medias-buttons";
import Heading from "@/components/widgets/texts/heading";
import { cn } from "@/lib/tailwind";
import {
  normalizePortfolioItemName,
  PortfolioItem,
  portfolioItemSchema,
  PortfolioUploadVideoSchemaType,
} from "@/types/schemas";
import { useToast } from "@/hooks/use-toast";
import { useUploadFile } from "@/lib/files";
import { shouldApplyPortfolioSaveResult } from "@/lib/editor-revision";
import { captureException } from "@/lib/report";

const MemoizedVideoPreview = memo(({ uri }: { uri: string }) => (
  <MarkdownPreview
    className="w-full pointer-events-none"
    markdownString={uri}
  />
));
MemoizedVideoPreview.displayName = "MemoizedVideoPreview";

export function PortfolioTab({
  portfolioItems,
  isOwner,
  onSave,
  canSave = true,
  sourceRevision,
}: {
  portfolioItems: PortfolioItem[];
  isOwner: boolean;
  onSave: (
    newPortfolio: PortfolioItem[],
    itemType: "image" | "video" | "audio",
  ) => Promise<void>;
  canSave?: boolean;
  sourceRevision?: string | null;
}) {
  const { toast } = useToast();
  const uploadFile = useUploadFile();

  const effectiveRevision =
    sourceRevision !== undefined
      ? sourceRevision
      : canSave
        ? JSON.stringify(portfolioItems)
        : null;

  const [localPortfolio, setLocalPortfolio] =
    useState<PortfolioItem[]>(portfolioItems);
  const initialSyncedRevision = canSave ? effectiveRevision : null;
  const syncedRevisionRef = useRef<string | null>(initialSyncedRevision);
  const [syncedRevision, setSyncedRevision] = useState<string | null>(
    initialSyncedRevision,
  );
  const latestCanSaveRef = useRef(canSave);
  latestCanSaveRef.current = canSave;
  const latestRevisionRef = useRef<string | null>(effectiveRevision);
  latestRevisionRef.current = effectiveRevision;

  useEffect(() => {
    if (!canSave || effectiveRevision === null) {
      syncedRevisionRef.current = null;
      setSyncedRevision(null);
      setLocalPortfolio(portfolioItems);
      return;
    }
    if (syncedRevisionRef.current !== effectiveRevision) {
      setLocalPortfolio(portfolioItems);
      syncedRevisionRef.current = effectiveRevision;
      setSyncedRevision(effectiveRevision);
    }
  }, [canSave, effectiveRevision, portfolioItems]);

  const imageFileInputRef = useRef<HTMLInputElement>(null);
  const audioFileInputRef = useRef<HTMLInputElement>(null);

  const [isUploading, setIsUploading] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);
  const isMutationInFlightRef = useRef(false);

  const [videoDialogOpen, setVideoDialogOpen] = useState(false);
  const [previewDialogState, setPreviewDialogState] = useState<{
    isOpen: boolean;
    item: PortfolioItem;
  }>({ isOpen: false, item: {} as never });

  const t = useTranslations("portfolio");

  const handleSave = async (
    newPortfolio: PortfolioItem[],
    itemType: "image" | "video" | "audio",
    expectedRevision: string | null = effectiveRevision,
    showUploadSuccessToast = true,
  ): Promise<boolean> => {
    try {
      if (
        !canSave ||
        expectedRevision === null ||
        syncedRevision !== expectedRevision ||
        syncedRevisionRef.current !== expectedRevision ||
        !latestCanSaveRef.current ||
        latestRevisionRef.current !== expectedRevision
      ) {
        throw new Error(
          "Refusing to overwrite portfolio because editor state is out of sync with the decoded record.",
        );
      }

      await onSave(newPortfolio, itemType);

      if (
        shouldApplyPortfolioSaveResult({
          latestCanSave: latestCanSaveRef.current,
          latestRevision: latestRevisionRef.current,
          expectedRevision,
        })
      ) {
        setLocalPortfolio(newPortfolio);
      }
      if (showUploadSuccessToast) {
        toast({ title: t("upload-file-success") });
      }
      return true;
    } catch (error) {
      captureException(error);
      toast({ title: t("error-saving-portfolio"), variant: "destructive" });
      return false;
    }
  };

  const onDelete = async (item: PortfolioItem): Promise<boolean> => {
    if (!isOwner) return false;
    if (isMutationInFlightRef.current) {
      toast({ title: t("error-saving-portfolio"), variant: "destructive" });
      return false;
    }

    isMutationInFlightRef.current = true;
    try {
      setIsDeleting(true);
      const updated = localPortfolio.filter((p) => p.id !== item.id);
      const saved = await handleSave(
        updated,
        item.type,
        effectiveRevision,
        false,
      );

      if (saved) {
        toast({ title: t("delete-file-success") });
        setPreviewDialogState({ isOpen: false, item: {} as never });
      }
      return saved;
    } catch (err) {
      captureException(err);
      toast({ title: t("error-file-deleting"), variant: "destructive" });
      return false;
    } finally {
      setIsDeleting(false);
      isMutationInFlightRef.current = false;
    }
  };

  const onUpload = async (
    fileType: "image" | "audio",
    e: React.ChangeEvent<HTMLInputElement>,
  ) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (isMutationInFlightRef.current) {
      toast({ title: t("error-saving-portfolio"), variant: "destructive" });
      if (imageFileInputRef.current) imageFileInputRef.current.value = "";
      if (audioFileInputRef.current) audioFileInputRef.current.value = "";
      return;
    }
    const expectedRevision = effectiveRevision;
    isMutationInFlightRef.current = true;
    try {
      setIsUploading(true);

      const uri = await uploadFile(
        file,
        fileType === "image" ? IMAGE_FILE_SIZE_LIMIT : AUDIO_FILE_SIZE_LIMIT,
      );

      const newItem: PortfolioItem = portfolioItemSchema.parse({
        id: crypto.randomUUID(),
        type: fileType,
        name: normalizePortfolioItemName(file.name, fileType),
        uri,
        uploadedAt: new Date(),
      });

      await handleSave(
        [newItem, ...localPortfolio],
        fileType,
        expectedRevision,
      );
    } catch (error: unknown) {
      captureException(error);
      if (
        error instanceof Error &&
        error.message.includes("File size exceeds limit")
      ) {
        toast({
          variant: "destructive",
          title: t("error-filesize-exceeds-limit", {
            size:
              fileType === "image"
                ? IMAGE_FILE_SIZE_LIMIT_MB
                : AUDIO_FILE_SIZE_LIMIT_MB,
          }),
        });
      } else {
        toast({ title: t("error-file-uploading"), variant: "destructive" });
      }
    } finally {
      setIsUploading(false);
      isMutationInFlightRef.current = false;
      if (imageFileInputRef.current) imageFileInputRef.current.value = "";
      if (audioFileInputRef.current) audioFileInputRef.current.value = "";
    }
  };

  const handleVideoAdded = async (data: PortfolioUploadVideoSchemaType) => {
    if (isMutationInFlightRef.current) {
      toast({ title: t("error-saving-portfolio"), variant: "destructive" });
      return;
    }
    isMutationInFlightRef.current = true;
    try {
      const newItem: PortfolioItem = portfolioItemSchema.parse({
        id: crypto.randomUUID(),
        type: "video",
        name: normalizePortfolioItemName(data.uri, "video"),
        uri: data.uri,
        uploadedAt: new Date(),
      });

      await handleSave([newItem, ...localPortfolio], "video");
    } finally {
      isMutationInFlightRef.current = false;
    }
  };

  return (
    <div className="relative">
      <PortfolioPreviewDialog
        isOpen={previewDialogState.isOpen}
        onOpenChange={(open) =>
          setPreviewDialogState({ isOpen: open, item: {} as never })
        }
        item={previewDialogState.item}
        onDelete={onDelete}
        isDeleting={isDeleting}
        isAdmin={isOwner}
      />
      <PortfolioUploadVideoDialog
        isOpen={videoDialogOpen}
        onOpenChange={setVideoDialogOpen}
        onVideoAdded={handleVideoAdded}
      />

      {isOwner && !!localPortfolio.length && (
        <UploadMediasButtons
          imageFileInputRef={imageFileInputRef}
          audioFileInputRef={audioFileInputRef}
          isUploading={isUploading}
          setVideoDialogOpen={setVideoDialogOpen}
          className="mb-2"
        />
      )}

      {!!localPortfolio.length && (
        <Heading level={2} size="lg" className="mb-8">
          {t("recent-media-uploaded")} ({localPortfolio.length})
        </Heading>
      )}
      {/* Image upload */}
      <input
        ref={imageFileInputRef}
        type="file"
        className="hidden"
        onChange={(e) => onUpload("image", e)}
      />
      {/* Audio upload */}
      <input
        ref={audioFileInputRef}
        type="file"
        className="hidden"
        onChange={(e) => onUpload("audio", e)}
      />
      <div
        className="grid gap-4"
        style={{
          gridTemplateColumns: "repeat(auto-fit, minmax(350px, 1fr))",
          maxWidth: "100%",
        }}
      >
        {!localPortfolio.length && !isUploading && (
          <div className="flex flex-col justify-center text-muted-foreground gap-4">
            <EmptyList
              title={t("no-media-title")}
              description={isOwner ? t("no-media-description") : undefined}
            />

            {isOwner && (
              <UploadMediasButtons
                imageFileInputRef={imageFileInputRef}
                audioFileInputRef={audioFileInputRef}
                isUploading={isUploading}
                setVideoDialogOpen={setVideoDialogOpen}
              />
            )}
          </div>
        )}

        {isUploading && (
          <div className="max-w-[350px] w-full">
            <AspectRatio ratio={16 / 9}>
              <div className="h-full flex justify-center items-center border rounded border-muted">
                <Loader2 className="animate-spin" />
              </div>
            </AspectRatio>
          </div>
        )}

        {localPortfolio.map((item) => (
          <div
            className={cn(
              "w-full max-w-full relative",
              localPortfolio.length < 2 && "max-w-[400px]",
            )}
            key={item.id}
          >
            {item.type === "image" && (
              <AspectRatio
                ratio={16 / 9}
                onClick={() => setPreviewDialogState({ isOpen: true, item })}
              >
                <div className="h-full border rounded border-muted overflow-hidden">
                  <Web3Image
                    src={item.uri}
                    alt={`${item.name}-bg`}
                    fill
                    className={cn(
                      "object-cover rounded blur brightness-[75%]",
                      "hover:brightness-[60%] transition-all",
                    )}
                  />
                  <Web3Image
                    src={item.uri}
                    alt={item.name}
                    fill
                    className={cn(
                      "object-contain rounded cursor-pointer",
                      "hover:brightness-[60%] transition-all",
                    )}
                  />
                </div>
              </AspectRatio>
            )}

            {item.type === "audio" && (
              <AspectRatio
                ratio={16 / 9}
                onClick={() => setPreviewDialogState({ isOpen: true, item })}
              >
                <div className="h-full border rounded border-muted overflow-hidden flex items-center justify-center bg-muted cursor-pointer hover:brightness-90 transition">
                  <AudioWaveform className="w-16 h-16 text-main" />
                </div>
              </AspectRatio>
            )}

            {item.type === "video" && (
              <AspectRatio
                ratio={16 / 9}
                onClick={() => setPreviewDialogState({ isOpen: true, item })}
              >
                <div className="h-full w-full border rounded border-muted overflow-hidden flex items-center justify-center bg-muted cursor-pointer hover:brightness-90 transition">
                  <MemoizedVideoPreview uri={item.uri} />
                </div>
              </AspectRatio>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}
