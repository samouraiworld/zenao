package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"time"

	"codeberg.org/go-pdf/fpdf"
	"github.com/gnolang/gno/tm2/pkg/commands"
	"github.com/samouraiworld/zenao/backend/gzdb"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/skip2/go-qrcode"
	"go.uber.org/zap"
)

//go:embed images/logo.png
var logoFile embed.FS

type genPdfTicketConfig struct {
	eventID      string
	ticketSecret string
	dbPath       string
	output       string
}

func (conf *genPdfTicketConfig) RegisterFlags(flset *flag.FlagSet) {
	flset.StringVar(&conf.eventID, "event-id", "", "Event ID")
	flset.StringVar(&conf.ticketSecret, "ticket-secret", "", "Ticket secret")
	flset.StringVar(&conf.dbPath, "db", "dev.db", "DB, can be a file or a libsql dsn")
	flset.StringVar(&conf.output, "output", "", "Output path")
}

func newGenPdfTicketCmd() *commands.Command {
	var genPdfTicketConf genPdfTicketConfig
	return commands.NewCommand(
		commands.Metadata{
			Name:       "gen-pdf-ticket",
			ShortUsage: "gen-pdf-ticket",
			ShortHelp:  "generate a PDF ticket",
		},
		&genPdfTicketConf,
		func(ctx context.Context, args []string) error {
			if err := useIPFSGatewayURLFromEnv(); err != nil {
				return err
			}
			return execGenPdfTicket(&genPdfTicketConf)
		},
	)
}

func execGenPdfTicket(genPdfTicketConf *genPdfTicketConfig) error {
	logger, err := zap.NewDevelopment()
	if err != nil {
		return err
	}

	db, err := gzdb.SetupDB(genPdfTicketConf.dbPath)
	if err != nil {
		return err
	}

	event, err := db.GetEvent(genPdfTicketConf.eventID)
	if err != nil {
		return err
	}

	pdf, err := GeneratePDFTicket(event, genPdfTicketConf.ticketSecret, "John Doe", "john.doe@example.com", time.Now(), nil, logger)
	if err != nil {
		return err
	}

	outputPath := genPdfTicketConf.output
	if outputPath == "" {
		outputPath = fmt.Sprintf("%s.pdf", event.Title)
	}
	err = os.WriteFile(outputPath, pdf, 0644)
	if err != nil {
		return err
	}

	return nil
}

// qrCodePNG renders a ticket secret as a PNG QR code, used both inline in
// ticket emails and as a fallback alongside the attached PDF. The quiet zone
// (border) is kept here for reliable scanning from a phone screen.
func qrCodePNG(content string, size int) ([]byte, error) {
	qr, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return nil, fmt.Errorf("failed to generate QR code: %w", err)
	}
	return qr.PNG(size)
}

// GeneratePDFTicket renders a printable PDF ticket. qrPNG is an optional
// pre-rendered QR PNG (encoding ticketSecret) so callers that also embed the QR
// inline in an email can reuse a single encode; when empty it is generated here.
func GeneratePDFTicket(event *zeni.Event, ticketSecret string, DisplayName string, email string, purchaseDate time.Time, qrPNG []byte, logger *zap.Logger) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	tr := pdf.UnicodeTranslatorFromDescriptor("cp1252")

	pdf.SetTitle(fmt.Sprintf("Ticket - %s", event.ID), true)
	pdf.SetAuthor("Zenao", true)
	pdf.SetCreationDate(time.Now())
	pdf.AddPage()

	// A4 size (210x297mm)
	pageWidth := 210.0
	pageHeight := 297.0
	maxTextWidth := pageWidth / 2
	widthMargin := 10.0

	pdf.SetFont("Helvetica", "B", 24)
	pdf.SetTextColor(0, 0, 0)
	pdf.SetXY(widthMargin, 10.0)
	pdf.MultiCell(pageWidth-widthMargin*2, 12, tr(event.Title), "", "", false)

	imgWidth := pageWidth - 20
	imgHeight := (imgWidth * 9) / 16
	imgX := 10.0
	imgY := pageHeight/2 - imgHeight/2

	if event.ImageURI != "" {
		imageURL := web2URL(event.ImageURI)
		if err := embedImageURL(pdf, imageURL, imgX, imgY, imgWidth, imgHeight); err != nil {
			if errors.Is(err, errImageURLBlocked) {
				logger.Warn("event image refused by fetch policy", zap.String("event-id", event.ID), zap.Error(err))
			} else {
				logger.Error("failed to embed image", zap.String("event-id", event.ID), zap.Error(err))
			}
			drawImagePlaceholder(pdf, imgX, imgY, imgWidth, imgHeight)
		}
	} else {
		drawImagePlaceholder(pdf, imgX, imgY, imgWidth, imgHeight)
	}

	infoY := imgY - 58.0

	tz, err := event.Timezone()
	if err != nil {
		return nil, fmt.Errorf("failed to get timezone: %w", err)
	}
	pdf.SetFont("Helvetica", "B", 12)
	pdf.SetTextColor(0, 0, 0)
	pdf.SetXY(widthMargin, infoY)
	pdf.Cell(maxTextWidth, 6, tr("Date & Time"))
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetTextColor(51, 51, 51)
	pdf.SetXY(widthMargin, infoY+8)
	pdf.Cell(maxTextWidth, 5, tr(fmt.Sprintf("From: %s", event.StartDate.In(tz).Format("Monday, January 2, 2006 15:04"))))
	pdf.SetXY(widthMargin, infoY+15)
	pdf.Cell(maxTextWidth, 5, tr(fmt.Sprintf("To: %s", event.EndDate.In(tz).Format("Monday, January 2, 2006 15:04"))))

	pdf.SetFont("Helvetica", "B", 12)
	pdf.SetTextColor(0, 0, 0)
	pdf.SetXY(widthMargin, infoY+25)
	pdf.Cell(maxTextWidth, 6, tr("Location"))
	locStr, err := zeni.LocationToString(event.Location)
	if err != nil {
		return nil, fmt.Errorf("failed to convert location to string: %w", err)
	}
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetTextColor(51, 51, 51)
	pdf.SetXY(widthMargin, infoY+33)
	pdf.MultiCell(maxTextWidth, 5, tr(locStr), "", "", false)

	qrSize := 40.0
	qrX := pageWidth - qrSize - widthMargin
	qrY := infoY + 10

	if len(qrPNG) == 0 {
		qrPNG, err = qrCodePNG(ticketSecret, ticketEmailQRSize)
		if err != nil {
			return nil, err
		}
	}
	qrName := "ticket-qr-" + ticketSecret
	pdf.RegisterImageOptionsReader(qrName, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(qrPNG))
	pdf.ImageOptions(qrName, qrX, qrY, qrSize, qrSize, false, fpdf.ImageOptions{
		ImageType:             "PNG",
		ReadDpi:               true,
		AllowNegativePosition: false,
	}, 0, "")

	ticketInfoY := imgY + imgHeight + 10
	pdf.SetFont("Helvetica", "B", 12)
	pdf.SetTextColor(0, 0, 0)
	pdf.SetXY(widthMargin, ticketInfoY)
	pdf.Cell(maxTextWidth, 6, "Ticket Information")

	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetTextColor(51, 51, 51)
	pdf.SetXY(widthMargin, ticketInfoY+8)
	pdf.Cell(pageWidth-20, 5, tr(fmt.Sprintf("Customer: %s - %s", DisplayName, email)))
	pdf.SetXY(widthMargin, ticketInfoY+15)
	pdf.Cell(pageWidth-20, 5, tr(fmt.Sprintf("Purchase date: %s", purchaseDate.Format("January 2, 2006 15:04"))))

	pdf.SetAutoPageBreak(false, 0)

	bottomY := pageHeight - 15
	footerTextHeight := 5.0

	pdf.SetFont("Helvetica", "B", 8)
	pdf.SetTextColor(128, 128, 128)
	pdf.SetXY(10, bottomY)
	footerText := "Delivered by ZENAO - contact@zenao.io"
	pdf.Cell(float64(len(footerText)*2), footerTextHeight, footerText)

	logoSize := 12.0
	zenaoTextWidth := 20.0
	totalRightWidth := logoSize + zenaoTextWidth

	logoX := pageWidth - totalRightWidth - 10
	logoY := bottomY - (logoSize-footerTextHeight)/2

	logoBytes, err := logoFile.ReadFile("images/logo.png")
	if err != nil {
		logger.Error("failed to read embedded logo", zap.Error(err))
	} else {
		tmpFile, err := os.CreateTemp("", "zenao-logo-*.png")
		if err != nil {
			logger.Error("failed to create temporary file for logo", zap.Error(err))
		} else {
			tmpName := tmpFile.Name()
			defer os.Remove(tmpName)
			_, writeErr := tmpFile.Write(logoBytes)
			if closeErr := tmpFile.Close(); closeErr != nil && writeErr == nil {
				writeErr = closeErr
			}
			if writeErr != nil {
				logger.Error("failed to write logo to temporary file", zap.Error(writeErr))
			} else {
				pdf.ImageOptions(tmpName, logoX, logoY, logoSize, 0, false, fpdf.ImageOptions{
					ReadDpi:               true,
					AllowNegativePosition: false,
				}, 0, "")

				pdf.SetFont("Helvetica", "B", 14)
				pdf.SetTextColor(0, 0, 0)
				textY := logoY + (logoSize / 2) - 3
				pdf.SetXY(logoX+logoSize+2, textY)
				pdf.Cell(zenaoTextWidth, 6, "ZENAO")
			}
		}
	}

	pdf.SetAutoPageBreak(true, 0)

	var buf bytes.Buffer
	err = pdf.Output(&buf)
	if err != nil {
		return nil, fmt.Errorf("failed to generate PDF: %w", err)
	}

	return buf.Bytes(), nil
}

func drawImagePlaceholder(pdf *fpdf.Fpdf, x, y, width, height float64) {
	pdf.SetDrawColor(180, 180, 180)
	pdf.SetFillColor(240, 240, 240)
	pdf.Rect(x, y, width, height, "FD")

	pdf.SetFont("Helvetica", "I", 12)
	pdf.SetTextColor(120, 120, 120)
	pdf.SetXY(width/2-5, y+height/2-5)
	pdf.Cell(0, 10, "Event Image")
}

// ticketImageQuery asks the gateway for a resized image. The image fetch
// policy accepts only these parameters on the gateway.
const ticketImageQuery = "img-width=1280&img-height=720&img-quality=75&img-fit=cover"

// ticketImageURL returns the URL that ticket PDFs request for an image.
func ticketImageURL(imageURI string) string {
	return imageURI + "?" + ticketImageQuery
}

const maxTicketImageSide = 4096

func embedImageURL(pdf *fpdf.Fpdf, imageURI string, x, y, width, height float64) error {
	img, err := ticketImage(imageURI)
	if err != nil {
		return err
	}

	if pdf.Err() {
		// An earlier error is not ours to clear.
		return fmt.Errorf("pdf already failed: %w", pdf.Error())
	}
	opts := fpdf.ImageOptions{ImageType: "JPG"}
	info := pdf.RegisterImageOptionsReader(imageURI, opts, bytes.NewReader(img))
	if pdf.Err() || info == nil {
		err := pdf.Error()
		// fpdf ignores every call after an error: clear it so that the caller
		// can still draw the placeholder.
		pdf.ClearError()
		return fmt.Errorf("failed to register image: %v", err)
	}
	pdf.ImageOptions(imageURI, x, y, width, height, false, opts, 0, "")
	return nil
}

func embedImageWithFetcher(pdf *fpdf.Fpdf, fetcher *imageFetcher, imageURI string, x, y, width, height float64) error {
	data, err := fetcher.fetch(context.Background(), ticketImageURL(imageURI))
	if err != nil {
		return err
	}

	return embedImageBytes(pdf, data, x, y, width, height)
}

func embedImageBytes(pdf *fpdf.Fpdf, data []byte, x, y, width, height float64) error {
	contentType := http.DetectContentType(data)
	switch contentType {
	case "image/jpeg", "image/png", "image/gif":
	default:
		return fmt.Errorf("unsupported image type: %s", contentType)
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode image config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxTicketImageSide || cfg.Height > maxTicketImageSide ||
		int64(cfg.Width)*int64(cfg.Height) > maxTicketImagePixels {
		return fmt.Errorf("image dimensions %dx%d exceed limit", cfg.Width, cfg.Height)
	}

	// Decode and re-encode to baseline JPEG on a white background so fpdf never
	// invokes unbounded PNG/zlib decompression paths on untrusted inputs.
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode image: %w", err)
	}
	bounds := img.Bounds()
	opaque := image.NewRGBA(bounds)
	draw.Draw(opaque, bounds, image.White, image.Point{}, draw.Src)
	draw.Draw(opaque, bounds, img, bounds.Min, draw.Over)

	var cleanBuf bytes.Buffer
	if err := jpeg.Encode(&cleanBuf, opaque, &jpeg.Options{Quality: 85}); err != nil {
		return fmt.Errorf("encode image: %w", err)
	}

	imgFile, err := os.CreateTemp("", "event-image-*.jpg")
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %w", err)
	}
	defer os.Remove(imgFile.Name())
	defer imgFile.Close()

	if _, err := imgFile.Write(cleanBuf.Bytes()); err != nil {
		return fmt.Errorf("failed to write image data: %w", err)
	}

	opts := fpdf.ImageOptions{
		ReadDpi: true,
		// The cropped image may start left of the page edge; the clip hides it.
		AllowNegativePosition: true,
	}
	info := pdf.RegisterImageOptions(imgFile.Name(), opts)
	if pdf.Err() {
		return fmt.Errorf("failed to register image: %w", pdf.Error())
	}
	if info == nil || info.Width() <= 0 || info.Height() <= 0 {
		return fmt.Errorf("failed to register image: invalid size")
	}

	drawW := info.Width()
	drawH := info.Height()
	scale := max(width/drawW, height/drawH)
	drawW *= scale
	drawH *= scale
	pdf.ClipRect(x, y, width, height, false)
	pdf.ImageOptions(imgFile.Name(), x+(width-drawW)/2, y+(height-drawH)/2, drawW, drawH, false, opts, 0, "")
	pdf.ClipEnd()
	return nil
}
