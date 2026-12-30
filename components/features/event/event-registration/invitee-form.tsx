"use client";

import { Control, useFieldArray, useFormContext } from "react-hook-form";
import { Loader2, PlusIcon, Trash2Icon } from "lucide-react";
import { useTranslations } from "next-intl";
import { EventRegistrationFormSchemaType } from ".";
import { cn } from "@/lib/tailwind";
import { ButtonWithChildren } from "@/components/widgets/buttons/button-with-children";
import Text from "@/components/widgets/texts/text";
import { Label } from "@/components/shadcn/label";
import { FormFieldInputString } from "@/components/widgets/form/form-field-input-string";

export function InviteeForm({
  userId,
  loading,
}: {
  userId?: string | null;
  loading: boolean;
}) {
  const t = useTranslations("event");
  const { control } = useFormContext<EventRegistrationFormSchemaType>();

  const {
    fields: optionFields,
    append: appendOption,
    remove: removeOption,
  } = useFieldArray({
    control,
    name: "guests",
  });

  const onClickAddOption = () => {
    appendOption({ email: "" });
  };

  return (
    <div className="flex w-full sm:flex-row items-center sm:h-full">
      <div className="flex flex-col gap-2 w-full">
        {optionFields.length > 0 && <Label>{t("guests")}</Label>}
        <div className="flex flex-col gap-2">
          {optionFields.map((field, index) => (
            <InviteeFormItem
              key={field.id}
              index={index}
              name={`guests.${index}.email`}
              control={control}
              onClickRemove={() => removeOption(index)}
              canRemove={!userId ? optionFields.length > 0 : true}
              loading={loading}
            />
          ))}

          <div className="flex justify-between items-center w-full">
            {optionFields.length < 5 && (
              <AddOptionButton onClick={onClickAddOption} loading={loading} />
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

function InviteeFormItem({
  index,
  name,
  control,
  onClickRemove,
  canRemove,
  loading,
}: {
  index: number;
  name: `guests.${number}.email`;
  control: Control<EventRegistrationFormSchemaType>;
  onClickRemove: () => void;
  canRemove: boolean;
  loading?: boolean;
}) {
  const t = useTranslations("event.invitee-form");
  const tEvent = useTranslations("event");

  return (
    <div className="flex flex-row items-baseline gap-2 w-full">
      <FormFieldInputString
        control={control}
        name={name}
        placeholder={t("email-placeholder")}
        ariaLabel={tEvent("checkout-guest-email-aria-label", {
          index: index + 1,
        })}
        className="w-full"
        disabled={loading}
      />
      {loading && (
        <div className="h-12 flex items-center">
          <Loader2 size={24} className="animate-spin" />
        </div>
      )}
      {!loading && canRemove && <RemoveOptionButton onClick={onClickRemove} />}
    </div>
  );
}

function AddOptionButton({
  onClick,
  loading,
}: {
  onClick: () => void;
  loading?: boolean;
}) {
  const t = useTranslations("event.invitee-form");

  return (
    <div onClick={onClick}>
      <ButtonWithChildren
        type="button"
        variant="outline"
        className="flex flex-row w-full md:w-fit justify-start rounded"
        disabled={loading}
      >
        <div className="flex flex-row justify-start items-center w-full">
          <PlusIcon className="size-4 dark:text-white text-black" />
          <Text className="text-sm ml-2">{t("add-a-friend")}</Text>
        </div>
      </ButtonWithChildren>
    </div>
  );
}

function RemoveOptionButton({
  onClick,
  className,
}: {
  onClick: () => void;
  className?: string;
}) {
  return (
    <div
      onClick={onClick}
      className={cn(
        "hover:cursor-pointer hover:bg-destructive flex items-center justify-center rounded-full size-11 aspect-square",
        className,
      )}
    >
      <Trash2Icon className="size-4" />
    </div>
  );
}
