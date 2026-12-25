# -*- coding: utf-8 -*-
"""Native MoviePlayer with catalog-specific exit and no URL history."""
from __future__ import absolute_import
import time

from enigma import eServiceReference
from Components.ActionMap import ActionMap
from Components.config import config
from Screens.InfoBar import MoviePlayer


# A stream that ends this soon after opening never really started: the
# provider refused it (channel down, subscription, connection limit).
EARLY_END_S = 8
FAILED = "failed"


class CatalogPlayer(MoviePlayer):
    ENABLE_RESUME_SUPPORT = False

    def __init__(self, session, service):
        self._opened = time.time()
        try:
            self._previous_movie = config.usage.last_movie_played.value
        except Exception:  # DreamOS and Vu+ images do not remember the last film
            self._previous_movie = None
        MoviePlayer.__init__(self, session, service)
        self.skinName = "MoviePlayer"
        if self._previous_movie is not None:
            # OpenHDF saves cur_service on close. Restore its old value before that
            # handler so temporary provider credentials never enter last_movie_played.
            self.onClose.insert(0, self._forget_stream)
        if not hasattr(MoviePlayer, "leavePlayerOnExit"):
            # There the Back key only hides the bar with the time.
            self["buketmatik_back"] = ActionMap(["OkCancelActions"], {"cancel": self._back})

    def play_other(self, service):
        """Another film was chosen in the web interface."""
        self._opened = time.time()
        if hasattr(self, "cur_service"):
            self.cur_service = service
        self.session.nav.playService(service)

    def _back(self):
        if getattr(self, "shown", False):
            self.hide()
        else:
            self.close()

    def _forget_stream(self):
        self.cur_service = eServiceReference(self._previous_movie)

    def leavePlayer(self):
        self.close()

    def leavePlayerOnExit(self):
        self.close()

    def showMovies(self):
        # The inherited recordings browser writes a resume point for the URL.
        self.close()

    def doEofInternal(self, playing):
        if playing and self.execing:
            # The catalog explains an early end instead of silently returning.
            self.close(FAILED if time.time() - self._opened < EARLY_END_S else None)
