terraform {
  required_providers {
    calagopus = {
      source = "zaemong/calagopus"
    }
  }
}

# url and api_key can also come from CALAGOPUS_URL and CALAGOPUS_API_KEY.
# username, password and totp_secret are only for calagopus_session_settings, and can
# also come from CALAGOPUS_USERNAME, CALAGOPUS_PASSWORD and CALAGOPUS_TOTP_SECRET.
provider "calagopus" {
  url      = "https://panel.example.com"
  username = "terraform"
}
