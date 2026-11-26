# -*- coding: utf-8 -*-
"""eTimer callbacks that work on every image."""

from __future__ import absolute_import


def connect(timer, fn):
    """Runs fn whenever timer fires.

    Most images (openATV, OpenPLi, VTi, ...) give eTimer a callback list;
    DreamOS has a timeout signal instead, whose connection stops working once
    it is garbage collected. Keep what this returns for as long as the timer
    is used (it is None where the callback list is used)."""
    try:
        timer.callback.append(fn)
        return None
    except AttributeError:
        return timer.timeout.connect(fn)
