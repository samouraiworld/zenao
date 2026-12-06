import {
  Body,
  Button,
  Column,
  Container,
  Head,
  Html,
  Preview,
  Row,
  Section,
  Text,
} from "@react-email/components";
import React from "react";
import { EmailEventImg } from "./email-event-img";
import { EmailEventBox } from "./email-event-box";

// To generate an example, run `make generate && go run ./backend mail > purchase-confirmation.html`

export const PurchaseConfirmationEmail = () => (
  <Html>
    <Head />
    <Body style={main}>
      <Preview>{"{{.PreviewText}}"}</Preview>
      <Container style={container}>
        <EmailEventImg src="{{.ImageURL}}" />
        <Section style={welcome.section}>
          <Text style={welcome.text}>{"{{.WelcomeText}}"}</Text>
        </Section>
        <Section style={details.section}>
          <Row>
            <Column>
              {/* Text (not Heading) so the plain-text export does not
                  uppercase the {{.HeadingDetails}} placeholder */}
              <Text style={details.headingText}>{"{{.HeadingDetails}}"}</Text>
            </Column>
          </Row>
          <Row>
            <Column>
              <Text style={details.eventNameText}>{"{{.EventName}}"}</Text>
            </Column>
          </Row>
          <Row>
            <Column>
              <EmailEventBox
                title={`{{.DateAndTimeLabel}}`}
                icon={`{{.CalendarIconURL}}`}
                iconAlt="Calendar icon"
                content={`{{.TimeText}}`}
              />
            </Column>
          </Row>
          <Row>
            <Column>
              <EmailEventBox
                title={`{{.AddressLabel}}`}
                icon={`{{.PinIconURL}}`}
                iconAlt="Pin icon"
                content={`{{.LocationText}}`}
              />
            </Column>
          </Row>
          <Row>
            <Column>
              <Section style={order.box}>
                <Text style={order.title}>{"{{.OrderSummaryLabel}}"}</Text>
                <Text style={order.line}>
                  {"{{.OrderNumberLabel}} {{.OrderID}}"}
                </Text>
                <Text style={order.line}>
                  {"{{.AmountPaidLabel}} {{.AmountText}}"}
                </Text>
                <Text style={order.line}>
                  {"{{.SoldByLabel}} {{.SellerName}}"}
                </Text>
                {"{{if .SupportEmail}}"}
                <Text style={order.line}>
                  {"{{.SupportLabel}} {{.SupportEmail}}"}
                </Text>
                {"{{end}}"}
                {"{{if .SellerAddress}}"}
                <Text style={order.line}>
                  {"{{.BuyerAddressLabel}} {{.SellerAddress}}"}
                </Text>
                {"{{end}}"}
              </Section>
            </Column>
          </Row>
          <Row>
            <Column>
              <Text style={order.legal}>{"{{.LegalNote}}"}</Text>
            </Column>
          </Row>
          <Row>
            <Column>
              <Button href="{{.EventURL}}" style={details.seeEventButton}>
                {"{{.SeeEventLabel}}"}
              </Button>
            </Column>
          </Row>
        </Section>
      </Container>
    </Body>
  </Html>
);

export default PurchaseConfirmationEmail;

const main = {
  backgroundColor: "#ffffff",
  color: "#000000",
  fontFamily:
    '"Helvetica Neue",-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Oxygen-Sans,Ubuntu,Cantarell,sans-serif',
};

const container = {
  margin: "10px auto",
  maxWidth: 800,
  border: "1px solid #F5F5F5",
};

const welcome = {
  section: {
    padding: "48px 20px",
    height: 220,
    backgroundColor: "#000000",
    wordBreak: "break-word",
  },
  text: {
    color: "#FFFFFF",
    textAlign: "center",
    fontWeight: 500,
    margin: 0,
    fontSize: 48,
    lineHeight: 1.1,
    letterSpacing: -1.2,
  },
} as const;

const details = {
  section: {
    padding: "48px 20px",
  },
  headingText: {
    fontSize: 22,
    lineHeight: 1.3,
    fontWeight: 500,
    letterSpacing: -0.6,
    margin: 0,
    marginBottom: 8,
  },
  eventNameText: {
    fontSize: 28,
    fontWeight: 500,
    lineHeight: 1.3,
    letterSpacing: -0.6,
    margin: 0,
    marginBottom: 20,
  },
  seeEventButton: {
    backgroundColor: "#000000",
    color: "#FFFFFF",
    fontSize: 16,
    lineHeight: 1.3,
    width: "100%",
    borderRadius: 4,
    marginTop: 16,
    textAlign: "center",
    paddingTop: 14,
    paddingBottom: 14,
    fontWeight: 500,
  },
} as const;

const order = {
  box: {
    marginTop: 8,
    marginBottom: 8,
    backgroundColor: "#F5F5F5",
    borderRadius: 4,
    padding: 16,
  },
  title: {
    fontSize: 12,
    lineHeight: 1.3,
    color: "#666666",
    fontWeight: 500,
    letterSpacing: 0.5,
    margin: 0,
    marginBottom: 12,
  },
  line: {
    fontSize: 14,
    lineHeight: 1.5,
    fontWeight: 400,
    letterSpacing: -0.2,
    margin: 0,
    marginBottom: 4,
  },
  legal: {
    fontSize: 12,
    lineHeight: 1.4,
    color: "#666666",
    fontWeight: 400,
    letterSpacing: -0.1,
    margin: 0,
    marginTop: 8,
    marginBottom: 8,
  },
} as const;
